// SPDX-License-Identifier: LicenseRef-BOPOHA-NonCommercial
package usb

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unsafe"
)

func deviceDescriptor() []byte {
	b := make([]byte, 18)
	b[0], b[1], b[17] = 18, 1, 1
	binary.LittleEndian.PutUint16(b[8:], vendorID)
	binary.LittleEndian.PutUint16(b[10:], productID)
	return b
}

func configuration(parts ...[]byte) []byte {
	b := []byte{9, 2, 0, 0, 1, 1, 0, 0x80, 50}
	for _, p := range parts {
		b = append(b, p...)
	}
	binary.LittleEndian.PutUint16(b[2:], uint16(len(b)))
	return b
}

func interfaceDescriptor(number, alt, endpoints byte) []byte {
	return []byte{9, 4, number, alt, endpoints, 0xff, 0xff, 0x50, 0}
}

func endpointDescriptor(address byte) []byte {
	return []byte{7, 5, address, 2, 0, 2, 0}
}

func goodConfiguration() []byte {
	return configuration(interfaceDescriptor(0, 0, 2), endpointDescriptor(0x81), endpointDescriptor(2))
}

func TestSelectInterfaceKeepsAlternateSettingsSeparate(t *testing.T) {
	b := goodConfiguration()
	i, err := selectInterface(b)
	if err != nil || i != (Interface{0, 0x81, 2, 512, 512}) {
		t.Fatalf("selected %v: %v", i, err)
	}
	b = configuration(interfaceDescriptor(0, 0, 1), endpointDescriptor(0x81),
		interfaceDescriptor(0, 1, 1), endpointDescriptor(2))
	if _, err := selectInterface(b); err == nil {
		t.Fatal("combined endpoints from different alternate settings")
	}
	b = configuration(interfaceDescriptor(0, 0, 2), endpointDescriptor(0x81), endpointDescriptor(2),
		interfaceDescriptor(1, 0, 2), endpointDescriptor(0x83), endpointDescriptor(4))
	if _, err := selectInterface(b); err == nil {
		t.Fatal("accepted an ambiguous interface")
	}
}

func TestRejectMalformedDescriptors(t *testing.T) {
	good := goodConfiguration()
	for size := 0; size < len(good); size++ {
		b := bytes.Clone(good[:size])
		if len(b) >= 4 {
			binary.LittleEndian.PutUint16(b[2:], uint16(len(b)))
		}
		if _, err := selectInterface(b); err == nil {
			t.Fatalf("accepted a descriptor truncated at %d", size)
		}
	}
	for _, offset := range []int{9, 18, 25} {
		b := bytes.Clone(good)
		b[offset] = 0
		if _, err := selectInterface(b); err == nil {
			t.Fatalf("accepted zero length at %d", offset)
		}
	}
	b := bytes.Clone(good)
	b[13] = 3
	if _, err := selectInterface(b); err == nil {
		t.Fatal("accepted an endpoint count mismatch")
	}
}

type fakeSession struct {
	device, config []byte
	requests       []string
	claimed        bool
	bulkErr        error
}

func (s *fakeSession) readControl(typ, req byte, value, index uint16, size int) ([]byte, error) {
	if typ != 0x80 || index != 0 {
		return nil, errors.New("unexpected control request")
	}
	switch {
	case req == 6 && value == 0x0100 && size == 18:
		s.requests = append(s.requests, "device")
		return s.device, nil
	case req == 6 && value == 0x0200 && size == 9:
		s.requests = append(s.requests, "header")
		return s.config[:9], nil
	case req == 6 && value == 0x0200 && size == len(s.config):
		s.requests = append(s.requests, "config")
		return s.config, nil
	}
	return nil, errors.New("unexpected control request")
}

func (s *fakeSession) claim(number byte) error {
	if number != 0 {
		return errors.New("unexpected USB interface")
	}
	s.claimed = true
	s.requests = append(s.requests, "claim")
	return nil
}

func (s *fakeSession) readBulk(endpoint byte, size int) ([]byte, error) {
	if !s.claimed || endpoint != 0x81 || size != 50 {
		return nil, errors.New("unexpected bulk request")
	}
	s.requests = append(s.requests, "bulk-in")
	return nil, s.bulkErr
}

func (s *fakeSession) Close() error { return nil }

func TestProbeSendsOnlyStandardReadRequests(t *testing.T) {
	s := &fakeSession{device: deviceDescriptor(), config: goodConfiguration()}
	var out bytes.Buffer
	if err := probeSession(s, 1, &out); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.requests, []string{"device", "header", "config", "claim"}) {
		t.Fatalf("unexpected requests: %v", s.requests)
	}
	if !strings.Contains(out.String(), "USB control requests passed") {
		t.Fatal(out.String())
	}

}

func TestProbeStopsAtWrongDevice(t *testing.T) {
	s := &fakeSession{device: deviceDescriptor(), config: goodConfiguration()}
	s.device[10] ^= 1
	if err := probeSession(s, 1, &bytes.Buffer{}); err == nil {
		t.Fatal("accepted another USB device")
	}
	if !reflect.DeepEqual(s.requests, []string{"device"}) || s.claimed {
		t.Fatal("continued after a USB identity mismatch")
	}
}

func TestBackendRejectsWritesBeforeAnyIOCTL(t *testing.T) {
	s := &usbDevice{fd: -1, claimed: true}
	for _, req := range []byte{5, 8, 9, 0xf5, 0xfa, 0xfc} {
		if _, err := s.readControl(0x80, req, 0, 0, 18); err == nil || !strings.Contains(err.Error(), "not permitted") {
			t.Fatalf("request %x was not rejected: %v", req, err)
		}
	}
	if _, err := s.readControl(0, 6, 0x0100, 0, 18); err == nil || !strings.Contains(err.Error(), "not permitted") {
		t.Fatal("accepted a control OUT request")
	}
	if _, err := s.readBulk(2, 50); err == nil || !strings.Contains(err.Error(), "not permitted") {
		t.Fatal("accepted a bulk OUT endpoint")
	}
}

func TestUSBKernelStructureLayout(t *testing.T) {
	var c controlTransfer
	var b bulkTransfer
	if unsafe.Sizeof(c) != 24 || unsafe.Offsetof(c.Data) != 16 || unsafe.Sizeof(b) != 24 || unsafe.Offsetof(b.Data) != 16 {
		t.Fatal("usbfs structures do not match the 64-bit Linux ABI")
	}
}

func TestStatusReplyValidation(t *testing.T) {
	b := make([]byte, 50)
	binary.LittleEndian.PutUint32(b, 0x53425355)
	binary.LittleEndian.PutUint32(b[4:], 0x12345678)
	b[13] = 2
	if status, err := statusReply(b); err != nil || status != 2 {
		t.Fatalf("status %d: %v", status, err)
	}
	for _, offset := range []int{0, 4, 13} {
		bad := bytes.Clone(b)
		bad[offset] ^= 0xff
		if _, err := statusReply(bad); err == nil {
			t.Fatalf("accepted corrupt status at %d", offset)
		}
	}
	if _, err := statusReply(b[:49]); err == nil {
		t.Fatal("accepted a short status reply")
	}
}

func TestListUsesDevicePathsWithoutSerialNumbers(t *testing.T) {
	root := t.TempDir()
	for name, product := range map[string]string{"target": "1195", "other": "8153"} {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		for file, value := range map[string]string{"idVendor": "0bda", "idProduct": product, "busnum": "1", "devnum": "34", "bConfigurationValue": "1", "serial": "PRIVATE"} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(value), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	devices, err := List(root)
	expected := []Device{{Path: "/dev/bus/usb/001/034", Bus: 1, Address: 34, Configuration: 1, sysfsPath: filepath.Join(root, "target")}}
	if err != nil || !reflect.DeepEqual(devices, expected) {
		t.Fatalf("devices %v: %v", devices, err)
	}
}

func TestProbeRejectsUnsafePowerStateBeforeOpeningUSB(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "power"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, state := range []struct{ control, status string }{
		{"auto", "suspended"}, {"auto", "active"}, {"on", "suspended"}, {"on", "resuming"},
	} {
		for file, value := range map[string]string{"control": state.control, "runtime_status": state.status} {
			if err := os.WriteFile(filepath.Join(root, "power", file), []byte(value), 0600); err != nil {
				t.Fatal(err)
			}
		}
		err := Probe(Device{sysfsPath: root}, 0, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "USB auto") && !strings.Contains(err.Error(), "not active") {
			t.Fatalf("probe continued with power %v: %v", state, err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "power/runtime_status"), []byte("active"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkPowerState(root); err != nil {
		t.Fatal(err)
	}
	if err := checkPowerState(t.TempDir()); err != nil {
		t.Fatalf("rejected a kernel without power controls: %v", err)
	}
}
