// SPDX-License-Identifier: LicenseRef-BOPOHA-NonCommercial AND MIT
package usb

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

const settingsSize = 3112
const settingsHash = "dd5ce8f46ca211d387151f17a380008ae7b1854ea6c17ce35b369ed97386f2b1"

// Accept only the unchanged 2 GiB DDR4 file from the BPI-M4 USB tool.
func checkSettings(b []byte) error {
	if len(b) != settingsSize || fmt.Sprintf("%x", sha256.Sum256(b)) != settingsHash {
		return errors.New("need the original hw_setting_2DDR4_2GB_2400.bin file with the required SHA256")
	}
	return nil
}

func ramFrame(enable bool, b []byte) [43]byte {
	var f [43]byte
	binary.LittleEndian.PutUint32(f[0:], 0x43425355)
	binary.LittleEndian.PutUint32(f[4:], 0x12345678)
	binary.LittleEndian.PutUint32(f[8:], uint32(len(b)))
	f[13], f[14], f[15], f[22] = 3, 28, 0xf5, 1
	if enable {
		f[15], f[16] = 0xfa, 6
	} else {
		binary.LittleEndian.PutUint32(f[17:], 0x01500000)
	}
	binary.LittleEndian.PutUint32(f[39:], crc32.ChecksumIEEE(b))
	return f
}

type ramSession interface {
	session
	writeRAM(endpoint byte, b []byte) error
}

func (s *usbDevice) writeRAM(endpoint byte, b []byte) error {
	if !s.claimed || endpoint&0xf0 != 0 || endpoint == 0 || !allowedRAMTransfer(b) {
		return errors.New("invalid RAM transfer")
	}
	return s.writeBulkBytes(endpoint, b)
}

// Call only after the RAM or SPI operation has checked its transfer.
func (s *usbDevice) writeBulkBytes(endpoint byte, b []byte) error {
	t := bulkTransfer{uint32(endpoint), uint32(len(b)), s.timeout, unsafe.Pointer(&b[0])}
	requestCode := uintptr(3<<30 | unsafe.Sizeof(t)<<16 | 'U'<<8 | 2)
	n, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(s.fd), requestCode, uintptr(unsafe.Pointer(&t)))
	runtime.KeepAlive(b)
	if e != 0 {
		return fmt.Errorf("send USB bulk transfer: %w", e)
	}
	if n != uintptr(len(b)) {
		return fmt.Errorf("short USB bulk transfer: %d of %d bytes", n, len(b))
	}
	return nil
}

func allowedRAMTransfer(b []byte) bool {
	if len(b) == settingsSize {
		return checkSettings(b) == nil
	}
	if bytes.Equal(b, []byte{'t', 'e', 's', 't', 0}) {
		return true
	}
	if len(b) != 43 {
		return false
	}
	f := ramFrame(true, []byte{'t', 'e', 's', 't', 0})
	if bytes.Equal(b, f[:]) {
		return true
	}
	f = ramFrame(false, make([]byte, settingsSize))
	binary.LittleEndian.PutUint32(f[39:], 0x7a997927)
	return bytes.Equal(b, f[:])
}

func ramStep(s ramSession, i Interface, enable bool, b []byte) error {
	f := ramFrame(enable, b)
	if err := s.writeRAM(i.Out, f[:]); err != nil {
		return err
	}
	if err := s.writeRAM(i.Out, b); err != nil {
		return err
	}
	reply, err := s.readBulk(i.In, 50)
	if err != nil {
		return err
	}
	status, err := statusReply(reply)
	if err != nil {
		return err
	}
	if status != 0 {
		return fmt.Errorf("RAM command 0x%02x failed with status %d", f[15], status)
	}
	return nil
}

func loadDDRSettings(s ramSession, i Interface, b []byte, settle func(), out io.Writer) error {
	if err := checkSettings(b); err != nil {
		return err
	}
	fmt.Fprintln(out, "Load the verified 2 GiB DDR4 settings into ROM SRAM. No flash write.")
	if err := ramStep(s, i, false, b); err != nil {
		return fmt.Errorf("DDR settings: %w", err)
	}
	fmt.Fprintln(out, "DDR settings command passed.")
	settle()
	return nil
}

func initRAM(s ramSession, i Interface, b []byte, settle func(), out io.Writer) error {
	if err := loadDDRSettings(s, i, b, settle, out); err != nil {
		return err
	}
	// The vendor DDR-enable command has a five-byte payload.
	if err := ramStep(s, i, true, []byte{'t', 'e', 's', 't', 0}); err != nil {
		return fmt.Errorf("DDR enable: %w", err)
	}
	fmt.Fprintln(out, "DDR enable command passed. No flash write.")
	return nil
}

func withRAMInterface(d Device, timeout time.Duration, action func(*usbDevice, Interface) error) (err error) {
	if err := checkPowerState(d.sysfsPath); err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(d.sysfsPath, "descriptors"))
	if err != nil || len(b) < 27 {
		return errors.New("cannot read the kernel USB descriptor copy")
	}
	if err := checkDevice(b[:18]); err != nil {
		return err
	}
	if int(binary.LittleEndian.Uint16(b[20:])) != len(b)-18 || b[23] != d.Configuration {
		return errors.New("kernel USB configuration copy changed")
	}
	i, err := selectInterface(b[18:])
	if err != nil {
		return err
	}
	s, err := openDevice(d, timeout)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	if err := s.claim(i.Number); err != nil {
		return err
	}
	return action(s, i)
}
