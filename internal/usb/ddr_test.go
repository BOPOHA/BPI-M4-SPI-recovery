// SPDX-License-Identifier: LicenseRef-BOPOHA-NonCommercial
package usb

import (
	"bytes"
	"encoding/hex"
	"errors"
	"io"
	"testing"
)

func TestRAMTransferLimits(t *testing.T) {
	f, _ := hex.DecodeString("5553424378563412280c000000031cf500000050010001000000000000000000000000000000002779997a")
	if !allowedRAMTransfer(f) {
		t.Fatal("the vendor DDR settings frame was rejected")
	}
	for _, offset := range []int{0, 4, 8, 12, 13, 14, 15, 16, 17, 22, 39} {
		bad := bytes.Clone(f)
		bad[offset] ^= 1
		if allowedRAMTransfer(bad) {
			t.Errorf("a changed frame field at %d was accepted", offset)
		}
	}
	if allowedRAMTransfer(make([]byte, settingsSize)) {
		t.Fatal("unverified DDR settings were accepted")
	}
	payload := []byte{'t', 'e', 's', 't', 0}
	golden, _ := hex.DecodeString("55534243785634120500000000031cfa0600000000000100000000000000000000000000000000d8dc6cdb")
	actual := ramFrame(true, payload)
	if !bytes.Equal(actual[:], golden) || !allowedRAMTransfer(actual[:]) {
		t.Fatal("DDR enable does not match the vendor frame")
	}
}

type fakeRAM struct {
	fakeSession
	writes   [][]byte
	writeErr error
}

func (s *fakeRAM) writeRAM(endpoint byte, b []byte) error {
	s.writes = append(s.writes, bytes.Clone(b))
	return s.writeErr
}

func TestBadSettingsSendNothing(t *testing.T) {
	s := &fakeRAM{}
	err := initRAM(s, Interface{Out: 2, In: 0x81}, make([]byte, settingsSize), func() { t.Fatal("unexpected delay") }, io.Discard)
	if err == nil || len(s.writes) != 0 {
		t.Fatal("bad settings reached the USB transfer")
	}
}

func TestRAMWriteFailureStops(t *testing.T) {
	s := &fakeRAM{writeErr: errors.New("test write error")}
	err := ramStep(s, Interface{Out: 2, In: 0x81}, true, []byte{'t', 'e', 's', 't', 0})
	if !errors.Is(err, s.writeErr) || len(s.writes) != 1 {
		t.Fatal("a failed command was followed by another transfer")
	}
}
