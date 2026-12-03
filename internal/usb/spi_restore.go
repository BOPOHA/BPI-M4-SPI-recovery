// SPDX-License-Identifier: BSD-3-Clause
package usb

import (
	"bytes"
	"crypto/aes"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"hash/crc32"
	"io"
	"time"
)

const spiUSBAddress = 0x88100000
const spiChunkSize = 256 * 1024
const spiUSBPiece = 16 * 1024
const spiChunks = spiCapacity / spiChunkSize
const spiCommitTimeout = 15 * time.Minute
const spiWaitTimeout = 5 * time.Minute

type preparedSPI struct {
	image, settings []byte
	hash            string
}

// The header and bounds must pass checkSPIImage before this function is used.
func spiRecords(image, key []byte) ([3][]byte, error) {
	var records [3][]byte
	cipher, err := aes.NewCipher(key)
	if err != nil {
		return records, err
	}
	if len(image) < spiHeader+96 {
		return records, errors.New("SPI image is too short for its records")
	}
	header := make([]byte, 16)
	cipher.Decrypt(header, image[spiHeader:spiHeader+16])
	offset := spiHeader + 96
	for i := range records {
		length := int(binary.LittleEndian.Uint32(header[4*i:])) + spiRecordTrailer
		if offset+length > len(image) {
			return records, errors.New("SPI record exceeds the image")
		}
		records[i] = image[offset : offset+length]
		offset += length
	}
	return records, nil
}

func prepareSPI(image, backup, key, settings []byte, hash, backupHash string) (preparedSPI, error) {
	var zero preparedSPI
	if err := checkSPIImage(image, key, hash); err != nil {
		return zero, fmt.Errorf("recovery image: %w", err)
	}
	if err := checkSPIImage(backup, key, backupHash); err != nil {
		return zero, fmt.Errorf("original backup: %w", err)
	}
	if err := checkPreservedSPI(image, backup, key); err != nil {
		return zero, err
	}
	if err := checkSettings(settings); err != nil {
		return zero, err
	}
	// Keep a private copy. A caller must not change the checked bytes later.
	return preparedSPI{bytes.Clone(image), bytes.Clone(settings), hash}, nil
}

func checkPreservedSPI(image, backup, key []byte) error {
	targetRecords, err := spiRecords(image, key)
	if err != nil {
		return err
	}
	backupRecords, err := spiRecords(backup, key)
	if err != nil {
		return err
	}
	if !bytes.Equal(image[:spiHeader], backup[:spiHeader]) ||
		!bytes.Equal(targetRecords[0], backupRecords[0]) ||
		!bytes.Equal(targetRecords[2], backupRecords[2]) ||
		!bytes.Equal(image[spiFactory:], backup[spiFactory:]) {
		return errors.New("recovery image changes the saved ROM, board parameters, DDR record, FSBL, or factory area")
	}
	return nil
}

// One full NOR transfer has 64 chunks at the same byte address. The final
// chunk selects erase and program. Never split it into smaller flash rounds.
func spiFrame(piece []byte, index int) ([43]byte, error) {
	var f [43]byte
	if len(piece) != spiChunkSize || index < 0 || index >= spiChunks {
		return f, errors.New("need one complete SPI chunk within the 16 MiB image")
	}
	binary.LittleEndian.PutUint32(f[:], 0x43425355)
	binary.LittleEndian.PutUint32(f[4:], 0x12345678)
	binary.LittleEndian.PutUint32(f[8:], spiChunkSize)
	f[13] = 0x10 // Request the reference ROM's CRC32 check for each chunk.
	if index == 0 {
		f[13] |= 1
	}
	if index == spiChunks-1 {
		f[13] |= 3
	}
	f[14], f[15], f[16], f[22] = 28, 0xf4, 1, 1
	binary.LittleEndian.PutUint32(f[17:], spiUSBAddress)
	binary.LittleEndian.PutUint32(f[39:], crc32.ChecksumIEEE(piece))
	return f, nil
}

type spiSession interface {
	writeSPI(endpoint byte, b []byte) error
	readSPIStatus(endpoint byte, timeout time.Duration) ([]byte, error)
}

// This transport is private to the checked complete-image operation.
func (s *usbDevice) writeSPI(endpoint byte, b []byte) error {
	if !s.claimed || endpoint != 2 || (len(b) != 43 && len(b) != spiUSBPiece) {
		return errors.New("invalid SPI transfer")
	}
	if len(b) == 43 {
		var expected [43]byte
		binary.LittleEndian.PutUint32(expected[:], 0x43425355)
		binary.LittleEndian.PutUint32(expected[4:], 0x12345678)
		binary.LittleEndian.PutUint32(expected[8:], spiChunkSize)
		expected[13], expected[14], expected[15], expected[16], expected[22] = b[13], 28, 0xf4, 1, 1
		binary.LittleEndian.PutUint32(expected[17:], spiUSBAddress)
		copy(expected[39:], b[39:])
		if (b[13] != 0x11 && b[13] != 0x10 && b[13] != 0x13) || !bytes.Equal(b, expected[:]) {
			return errors.New("SPI frame does not select the complete NOR restore")
		}
	}
	return s.writeBulkBytes(endpoint, b)
}

func (s *usbDevice) readSPIStatus(endpoint byte, timeout time.Duration) ([]byte, error) {
	if timeout != 10*time.Second && timeout != spiCommitTimeout && timeout != spiWaitTimeout {
		return nil, errors.New("invalid SPI status timeout")
	}
	previous := s.timeout
	s.timeout = uint32(timeout.Milliseconds())
	defer func() { s.timeout = previous }()
	return s.readBulk(endpoint, 50)
}

// With SW2 at 1 and UBOOT KEY held, the vendor boot code selects forced USB.
// In that mode, the NOR field selects SPI. With SW2 at 0 and the key held,
// the boot code selects NAND. The USB device ID cannot distinguish these states.
func sendSPIImage(s spiSession, i Interface, p preparedSPI, keyRescue bool, out io.Writer) error {
	if !keyRescue {
		return errors.New("key rescue is required: power off, set SW2 to 1, hold UBOOT KEY, connect USB and power, then release the key")
	}
	if len(p.image) != spiCapacity || i.Out != 2 || i.In != 0x81 || i.OutPacket != 512 || i.InPacket != 512 {
		return errors.New("need a complete SPI image and the BPI-M4 bulk endpoints")
	}
	for index := 0; index < spiChunks; index++ {
		piece := p.image[index*spiChunkSize : (index+1)*spiChunkSize]
		frame, err := spiFrame(piece, index)
		if err != nil {
			return err
		}
		final := index == spiChunks-1
		failure := func(err error) error {
			if final {
				return fmt.Errorf("final SPI command result is unknown; keep board power connected; use wait-spi for the pending reply; do not retry or reset USB: %w", err)
			}
			return fmt.Errorf("SPI transfer stopped at chunk %d; no final erase and program command was sent; do not retry before a board power cycle: %w", index+1, err)
		}
		if final {
			fmt.Fprintln(out, "Send the final SPI chunk. The ROM can now erase and program the full chip. Keep board power connected.")
		}
		if err := s.writeSPI(i.Out, frame[:]); err != nil {
			return failure(err)
		}
		// Full USB packets keep one ROM transfer open across these host writes.
		for off := 0; off < len(piece); off += spiUSBPiece {
			if err := s.writeSPI(i.Out, piece[off:off+spiUSBPiece]); err != nil {
				return failure(err)
			}
		}
		wait := 10 * time.Second
		if final {
			wait = spiCommitTimeout
			fmt.Fprintln(out, "All 16 MiB sent. Wait for the final ROM reply. Keep board power connected.")
		}
		reply, err := s.readSPIStatus(i.In, wait)
		if err != nil {
			return failure(err)
		}
		status, err := statusReply(reply)
		if err != nil {
			return failure(err)
		}
		if status != 0 {
			return failure(fmt.Errorf("ROM status %d", status))
		}
		if index == 0 {
			fmt.Fprintln(out, "First chunk accepted. The final erase and program command has not been sent.")
		}
		if index == 0 || (index+1)%8 == 0 {
			fmt.Fprintf(out, "SPI chunk %d of %d: ROM status 0.\n", index+1, spiChunks)
		}
	}
	fmt.Fprintln(out, "The ROM returned status 0 for the complete SPI transfer.")
	fmt.Fprintln(out, "SPI readback was not performed. A boot test must confirm recovery.")
	return nil
}

func restoreSPI(d Device, p preparedSPI, keyRescue bool, out io.Writer) (err error) {
	if !keyRescue {
		return errors.New("key rescue is required before USB access")
	}
	if err := checkPowerState(d.sysfsPath); err != nil {
		return err
	}
	s, err := openDevice(d, 10*time.Second)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	// Require normal descriptors on a fresh rescue session before DDR setup.
	i, err := readInterface(s, d.Configuration, out)
	if err != nil {
		return err
	}
	if i.Out != 2 || i.In != 0x81 || i.OutPacket != 512 || i.InPacket != 512 {
		return errors.New("unexpected BPI-M4 bulk endpoints")
	}
	if err := s.claim(i.Number); err != nil {
		return err
	}
	if err := initRAM(s, i, p.settings, func() { time.Sleep(1500 * time.Millisecond) }, out); err != nil {
		return fmt.Errorf("DDR setup failed; no SPI command was sent; power-cycle before another test: %w", err)
	}
	return sendSPIImage(s, i, p, keyRescue, out)
}

const restoreUsage = `Usage: bpi-m4-usb-recovery restore --image FILE --header-key FILE --sha256 HASH
       --backup FILE --backup-sha256 HASH --settings FILE --ram-gib 2
       [--write --key-rescue --device /dev/bus/usb/BBB/DDD]
Without --write: check files and print the plan. No USB or board operation.
With --write: load DDR settings and restore all 16 MiB of NOR SPI.
Use --key-rescue only after entry with SW2 at 1 and UBOOT KEY held.
USB detection does not prove SPI selection. UART is not required.
eMMC writes are not supported. USB readback is not available.
`

const installUsage = `Usage: bpi-m4-usb-recovery install --image FILE --header-key FILE --sha256 HASH
       --settings FILE --ram-gib 2 [--write --key-rescue --device /dev/bus/usb/BBB/DDD]
Use only an image from prepare-install. No board backup is required.
Factory settings will be erased. This new image needs a board boot test.
Without --write: check files only. No USB or board operation.
With --write: load DDR settings and program all 16 MiB of NOR SPI.
Use --key-rescue only after entry with SW2 at 1 and UBOOT KEY held.
USB detection does not prove SPI selection. UART is not required.
eMMC writes are not supported. USB readback is not available.
`

func runRestore(args []string, out, errout io.Writer) int {
	return runSPIProgram(args, out, errout, false)
}

func runSPIProgram(args []string, out, errout io.Writer, install bool) int {
	command, help := "restore", restoreUsage
	if install {
		command, help = "install", installUsage
	}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(errout)
	fs.Usage = func() { fmt.Fprint(errout, help) }
	imagePath := fs.String("image", "", "complete recovery SPI image")
	backupPath := fs.String("backup", "", "complete original backup from this board")
	keyPath := fs.String("header-key", "", "16-byte SPI header key file")
	hash := fs.String("sha256", "", "trusted recovery image SHA256")
	backupHash := fs.String("backup-sha256", "", "trusted original backup SHA256")
	settingsPath := fs.String("settings", "", "original BPI-M4 2 GiB DDR4 settings file")
	ram := fs.Int("ram-gib", 0, "physical board RAM; only 2 GiB is supported")
	write := fs.Bool("write", false, "erase and restore the complete SPI chip")
	keyRescue := fs.Bool("key-rescue", false, "confirm entry with SW2 at 1 and UBOOT KEY held during power-on")
	path := fs.String("device", "", "select the current USB device path")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}
	if install && (*backupPath != "" || *backupHash != "") {
		fs.Usage()
		return 1
	}
	if fs.NArg() != 0 || *imagePath == "" || (!install && *backupPath == "") || *keyPath == "" || *hash == "" || (!install && *backupHash == "") || *settingsPath == "" || *ram != 2 || *write && *path == "" || !*write && *path != "" {
		fs.Usage()
		return 1
	}
	fail := func(err error) int { fmt.Fprintln(errout, "bpi-m4-usb-recovery:", err); return 1 }
	if *write && !*keyRescue {
		return fail(errors.New("--write requires --key-rescue; enter rescue with SW2 at 1 and the key held during power-on"))
	}
	image, err := readRegularFile(*imagePath, spiCapacity)
	if err != nil {
		return fail(err)
	}
	var backup []byte
	if !install {
		backup, err = readRegularFile(*backupPath, spiCapacity)
		if err != nil {
			return fail(err)
		}
	}
	key, err := readRegularFile(*keyPath, 16)
	if err != nil {
		return fail(err)
	}
	settings, err := readRegularFile(*settingsPath, settingsSize)
	if err != nil {
		return fail(err)
	}
	var p preparedSPI
	if install {
		p, err = prepareInstall(image, key, settings, *hash)
	} else {
		p, err = prepareSPI(image, backup, key, settings, *hash, *backupHash)
	}
	if err != nil {
		return fail(err)
	}
	fmt.Fprintf(out, "Recovery image SHA256: %s\n", p.hash)
	if install {
		fmt.Fprintln(out, "Public 2 GiB ROM, parameters, DDR, and FSBL checks passed. Factory settings will be erased.")
		fmt.Fprintln(out, "This new image needs a board boot test.")
	} else {
		fmt.Fprintln(out, "Image and original backup checks passed. Saved ROM, board parameters, DDR, FSBL, and factory area match.")
	}
	fmt.Fprintln(out, "Plan: key rescue with SW2 at 1, original 2 GiB DDR4 settings, then the complete 16 MiB SPI write at offset 0.")
	fmt.Fprintln(out, "The final chunk can erase the full SPI chip. USB cannot confirm the boot mode or read back SPI.\nUse key rescue only. Automatic rescue after a failed boot is not supported by this write command.")
	if !*write {
		fmt.Fprintln(out, "Plan only. No USB or board operation.")
		return 0
	}
	devices, err := List("/sys/bus/usb/devices")
	if err != nil {
		return fail(err)
	}
	var d *Device
	for n := range devices {
		if devices[n].Path == *path {
			d = &devices[n]
		}
	}
	if d == nil {
		return fail(errors.New("the selected Realtek rescue device is not connected"))
	}
	fmt.Fprintf(out, "USB: 0bda:1195 %s\n", d.Path)
	if err := restoreSPI(*d, p, *keyRescue, out); err != nil {
		return fail(err)
	}
	return 0
}
