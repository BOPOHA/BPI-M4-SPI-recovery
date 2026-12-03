// SPDX-License-Identifier: BSD-3-Clause
package usb

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash"
	"hash/crc32"
	"io"
	"strings"
	"testing"
	"time"
)

func TestNORFrameUsesBytesCRCAndOneFullRound(t *testing.T) {
	piece := make([]byte, spiChunkSize)
	f, err := spiFrame(piece, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := "55534243785634120000040000111cf4010000108800010000000000000000000000000000000022ea0ee2"
	if hex.EncodeToString(f[:]) != want {
		t.Fatal("NOR frame differs from the reference fields and independent CRC vector")
	}
	for n := 0; n < spiChunks; n++ {
		f, err := spiFrame(piece, n)
		if err != nil {
			t.Fatal(err)
		}
		indicator := byte(0x10)
		if n == 0 {
			indicator = 0x11
		}
		if n == spiChunks-1 {
			indicator = 0x13
		}
		if f[13] != indicator || f[22] != 1 || binary.LittleEndian.Uint32(f[17:]) != spiUSBAddress {
			t.Fatal("NOR transfer changes the round, address, or flash type")
		}
	}
	for _, n := range []int{-1, spiChunks} {
		if _, err := spiFrame(piece, n); err == nil {
			t.Fatal("accepted a chunk outside the full image")
		}
	}
	if _, err := spiFrame(piece[:len(piece)-1], 0); err == nil {
		t.Fatal("accepted a short final image")
	}
}

type fakeSPI struct {
	t                           *testing.T
	chunk, payloadBytes, writes int
	frame                       [43]byte
	data                        hash.Hash32
	total                       hash.Hash
	failWrite                   int
	failStatus                  int
	final                       bool
}

func newFakeSPI(t *testing.T) *fakeSPI {
	return &fakeSPI{t: t, data: crc32.NewIEEE(), total: sha256.New(), failWrite: -1, failStatus: -1}
}

func (s *fakeSPI) writeSPI(endpoint byte, b []byte) error {
	s.t.Helper()
	if s.writes == s.failWrite {
		s.writes++
		return errors.New("test OUT failure")
	}
	s.writes++
	if endpoint != 2 {
		s.t.Fatal("unexpected SPI OUT endpoint")
	}
	if s.payloadBytes == 0 {
		if len(b) != 43 {
			s.t.Fatal("expected one SPI command before its payload")
		}
		copy(s.frame[:], b)
		if b[13] == 0x13 {
			s.final = true
		}
		s.payloadBytes = -1
		s.data.Reset()
		return nil
	}
	if len(b) != spiUSBPiece {
		s.t.Fatal("payload does not use complete 16 KiB USB pieces")
	}
	if s.payloadBytes == -1 {
		s.payloadBytes = 0
	}
	s.payloadBytes += len(b)
	if s.payloadBytes > spiChunkSize {
		s.t.Fatal("payload exceeds the declared chunk")
	}
	s.data.Write(b)
	s.total.Write(b)
	return nil
}

func (s *fakeSPI) readSPIStatus(endpoint byte, timeout time.Duration) ([]byte, error) {
	s.t.Helper()
	if endpoint != 0x81 || s.payloadBytes != spiChunkSize {
		s.t.Fatal("status read before the full payload")
	}
	expectedTimeout := 10 * time.Second
	if s.chunk == spiChunks-1 {
		expectedTimeout = spiCommitTimeout
	}
	if timeout != expectedTimeout {
		s.t.Fatal("unexpected SPI status timeout")
	}
	if s.data.Sum32() != binary.LittleEndian.Uint32(s.frame[39:]) {
		s.t.Fatal("payload differs from its command CRC")
	}
	reply := make([]byte, 50)
	binary.LittleEndian.PutUint32(reply, 0x53425355)
	binary.LittleEndian.PutUint32(reply[4:], 0x12345678)
	if s.chunk == s.failStatus {
		reply[13] = 1
	}
	s.chunk++
	s.payloadBytes = 0
	return reply, nil
}

func spiTestInterface() Interface { return Interface{Out: 2, In: 0x81, OutPacket: 512, InPacket: 512} }

func TestRestoreSendsExactlyTheWholeImageThenReportsUnverified(t *testing.T) {
	image := make([]byte, spiCapacity)
	for n := range image {
		image[n] = byte(n / 7)
	}
	s := newFakeSPI(t)
	var out bytes.Buffer
	if err := sendSPIImage(s, spiTestInterface(), preparedSPI{image: image}, true, &out); err != nil {
		t.Fatal(err)
	}
	if s.chunk != spiChunks || s.writes != spiChunks*(1+spiChunkSize/spiUSBPiece) || !s.final {
		t.Fatal("restore did not use exactly one complete NOR transfer")
	}
	sum := sha256.Sum256(image)
	if !bytes.Equal(sum[:], s.total.Sum(nil)) {
		t.Fatal("USB payload differs from the complete image")
	}
	if strings.Contains(out.String(), "UART") {
		t.Fatal("transfer still requires UART")
	}
	if !strings.Contains(out.String(), "SPI readback was not performed") || strings.Contains(out.String(), "recovery passed") {
		t.Fatal("restore claims verified recovery without readback or a boot test")
	}
}

func TestRestoreStopsBeforeFinalOnAnyEarlierFailure(t *testing.T) {
	for _, failAt := range []int{0, 1, 8, 17, 42 * (1 + spiChunkSize/spiUSBPiece)} {
		s := newFakeSPI(t)
		s.failWrite = failAt
		err := sendSPIImage(s, spiTestInterface(), preparedSPI{image: make([]byte, spiCapacity)}, true, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "no final erase and program command was sent") || s.final || s.writes != failAt+1 {
			t.Fatal("a failed transfer was retried or reached the final command")
		}
	}
	for _, failAt := range []int{0, 1, 62} {
		s := newFakeSPI(t)
		s.failStatus = failAt
		err := sendSPIImage(s, spiTestInterface(), preparedSPI{image: make([]byte, spiCapacity)}, true, io.Discard)
		if err == nil || s.final || s.chunk != failAt+1 {
			t.Fatal("continued after a failed ROM reply")
		}
	}
}

func TestFinalFailureRequiresPowerAndDoesNotRetry(t *testing.T) {
	s := newFakeSPI(t)
	s.failStatus = spiChunks - 1
	err := sendSPIImage(s, spiTestInterface(), preparedSPI{image: make([]byte, spiCapacity)}, true, io.Discard)
	if err == nil || !s.final || s.chunk != spiChunks || !strings.Contains(err.Error(), "keep board power connected") || !strings.Contains(err.Error(), "result is unknown") {
		t.Fatal("final failure omitted the unknown flash state or power instruction")
	}
}

func TestRestoreRejectsShortImageBeforeAnyUSBTransfer(t *testing.T) {
	s := newFakeSPI(t)
	err := sendSPIImage(s, spiTestInterface(), preparedSPI{image: make([]byte, spiCapacity-1)}, true, io.Discard)
	if err == nil || s.writes != 0 {
		t.Fatal("short SPI image reached USB")
	}
}

func TestRestorePreservesBoardDataAcrossDifferentBootloaderSizes(t *testing.T) {
	original, key := testSPIImage(t, testBootRecord(bytes.Repeat([]byte{0x42}, 640)))
	target, _ := testSPIImage(t, testBootRecord(bytes.Repeat([]byte{0x24}, 1280)))
	if err := checkPreservedSPI(target, original, key); err != nil {
		t.Fatal(err)
	}
	records, err := spiRecords(target, key)
	if err != nil {
		t.Fatal(err)
	}
	fsblOffset := spiHeader + 96 + len(records[0]) + len(records[1])
	for _, off := range []int{0, 0x30000, spiHeader + 96, fsblOffset, spiFactory, spiCapacity - 1} {
		altered := bytes.Clone(target)
		altered[off] ^= 1
		if err := checkPreservedSPI(altered, original, key); err == nil {
			t.Fatal("accepted changed retained board data")
		}
	}
}

func TestRestoreChecksInputsBeforeUSBEnumeration(t *testing.T) {
	var out, errout bytes.Buffer
	code := runRestore([]string{"--image", "missing", "--backup", "missing", "--header-key", "missing", "--sha256", "missing", "--backup-sha256", "missing", "--settings", "missing", "--ram-gib", "2", "--write", "--device", "/dev/bus/usb/001/001"}, &out, &errout)
	if code != 1 || strings.Contains(out.String(), "USB:") {
		t.Fatal("invalid input reached USB")
	}
}

func TestMissingKeyRescueStopsBeforeUSB(t *testing.T) {
	s := newFakeSPI(t)
	if err := sendSPIImage(s, spiTestInterface(), preparedSPI{image: make([]byte, spiCapacity)}, false, io.Discard); err == nil || s.writes != 0 {
		t.Fatal("missing key rescue reached USB")
	}
	var out, errout bytes.Buffer
	for _, command := range []string{"flash", "install", "restore"} {
		args := []string{"--write", "--device", "/dev/bus/usb/001/001"}
		if command == "flash" {
			args = append(args, "--stage", "missing")
		} else {
			args = append(args, "--image", "missing", "--header-key", "missing", "--sha256", "missing", "--settings", "missing", "--ram-gib", "2")
			if command == "restore" {
				args = append(args, "--backup", "missing", "--backup-sha256", "missing")
			}
		}
		out.Reset()
		errout.Reset()
		var code int
		if command == "flash" {
			code = runFlash(args, &out, &errout)
		} else {
			code = runSPIProgram(args, &out, &errout, command == "install")
		}
		if code != 1 || !strings.Contains(errout.String(), "--write requires --key-rescue") || out.Len() != 0 {
			t.Fatalf("%s did not reject missing key rescue before file or USB access: %s", command, errout.String())
		}
	}
}
