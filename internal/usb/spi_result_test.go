// SPDX-License-Identifier: LicenseRef-BOPOHA-NonCommercial
package usb

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

type pendingSPI struct {
	reads, writes int
	err           error
	status        byte
}

func (s *pendingSPI) writeSPI(byte, []byte) error { s.writes++; return errors.New("unexpected write") }
func (s *pendingSPI) readSPIStatus(endpoint byte, timeout time.Duration) ([]byte, error) {
	s.reads++
	if endpoint != 0x81 || timeout != spiWaitTimeout {
		return nil, errors.New("unexpected pending reply request")
	}
	if s.err != nil {
		return nil, s.err
	}
	b := make([]byte, 50)
	binary.LittleEndian.PutUint32(b, 0x53425355)
	binary.LittleEndian.PutUint32(b[4:], 0x12345678)
	b[13] = s.status
	return b, nil
}
func TestPendingSPIReplyDoesNotResendACommand(t *testing.T) {
	s := &pendingSPI{}
	var out bytes.Buffer
	if err := readPendingSPIResult(s, spiTestInterface(), &out); err != nil {
		t.Fatal(err)
	}
	if s.writes != 0 || s.reads != 1 || !strings.Contains(out.String(), "readback was not performed") {
		t.Fatal("pending reply changed the board or claimed verification")
	}
	for _, s := range []*pendingSPI{{err: ErrNoReply}, {status: 8}} {
		if err := readPendingSPIResult(s, spiTestInterface(), io.Discard); err == nil || s.reads != 1 || s.writes != 0 {
			t.Fatal("failed pending reply was accepted or followed by a write")
		}
	}
}
func TestPendingSPIReplyTimeoutKeepsPowerInstruction(t *testing.T) {
	var out, errout bytes.Buffer
	if code := reportCommandError("wait-spi", ErrNoReply, &out, &errout); code != 2 {
		t.Fatal("wrong wait timeout status")
	}
	if !strings.Contains(out.String(), "Keep board power connected") || strings.Contains(out.String(), "board power cycle") {
		t.Fatal("pending SPI reply timeout asks for a power cycle")
	}
}
