// SPDX-License-Identifier: LicenseRef-BOPOHA-NonCommercial AND MIT
package usb

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var ErrNoReply = errors.New("no bulk USB reply before the timeout")

type controlTransfer struct {
	RequestType, Request byte
	Value, Index, Length uint16
	Timeout              uint32
	Data                 unsafe.Pointer
}

type bulkTransfer struct {
	Endpoint, Length, Timeout uint32
	Data                      unsafe.Pointer
}

type usbDevice struct {
	fd              int
	timeout         uint32
	interfaceNumber uint32
	claimed         bool
}

// Use the Linux usbfs API directly. Keep CGO disabled and use no shared library.
func openDevice(d Device, timeout time.Duration) (*usbDevice, error) {
	if d.Bus < 1 || d.Bus > 999 || d.Address < 1 || d.Address > 127 || d.Path != fmt.Sprintf("/dev/bus/usb/%03d/%03d", d.Bus, d.Address) {
		return nil, errors.New("invalid USB device path")
	}
	if timeout < time.Millisecond || timeout > 10*time.Second {
		return nil, errors.New("USB timeout must be from 1 ms to 10 seconds")
	}
	fd, err := syscall.Open(d.Path, syscall.O_RDWR|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		if errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM) {
			return nil, fmt.Errorf("USB probe needs read and write access to %s; the user must grant access manually", d.Path)
		}
		return nil, fmt.Errorf("open %s: %w", d.Path, err)
	}
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		syscall.Close(fd)
		return nil, err
	}
	major := (st.Rdev >> 8 & 0xfff) | (st.Rdev >> 32 & 0xfffff000)
	minor := (st.Rdev & 0xff) | (st.Rdev >> 12 & 0xffffff00)
	if st.Mode&syscall.S_IFMT != syscall.S_IFCHR || major != 189 || minor != uint64((d.Bus-1)*128+d.Address-1) {
		syscall.Close(fd)
		return nil, errors.New("USB path does not identify the selected usbfs device")
	}
	return &usbDevice{fd: fd, timeout: uint32(timeout.Milliseconds())}, nil
}

func (s *usbDevice) readControl(requestType, request byte, value, index uint16, size int) ([]byte, error) {
	// Permit only standard USB descriptor reads.
	allowed := requestType == 0x80 && index == 0 && request == 6 &&
		(value == 0x0100 && size == 18 || value>>8 == 2 && value&255 < 8 && size >= 9 && size <= 65535)
	if !allowed {
		return nil, errors.New("USB control request is not permitted by the probe")
	}
	b := make([]byte, size)
	t := controlTransfer{requestType, request, value, index, uint16(size), s.timeout, unsafe.Pointer(&b[0])}
	requestCode := uintptr(3<<30 | unsafe.Sizeof(t)<<16 | 'U'<<8)
	n, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(s.fd), requestCode, uintptr(unsafe.Pointer(&t)))
	runtime.KeepAlive(b)
	if e != 0 {
		return nil, e
	}
	if n > uintptr(size) {
		return nil, errors.New("USB control reply exceeds its buffer")
	}
	return b[:n], nil
}

func (s *usbDevice) claim(number byte) error {
	if s.claimed {
		return errors.New("USB interface is already claimed")
	}
	s.interfaceNumber = uint32(number)
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(s.fd), 2<<30|4<<16|'U'<<8|15, uintptr(unsafe.Pointer(&s.interfaceNumber)))
	if e != 0 {
		return e
	}
	s.claimed = true
	return nil
}

func (s *usbDevice) readBulk(endpoint byte, size int) ([]byte, error) {
	if !s.claimed || endpoint&0x80 == 0 || endpoint&0x70 != 0 || endpoint&15 == 0 || size != 50 {
		return nil, errors.New("USB bulk read is not permitted by the probe")
	}
	b := make([]byte, size)
	t := bulkTransfer{uint32(endpoint), uint32(size), s.timeout, unsafe.Pointer(&b[0])}
	requestCode := uintptr(3<<30 | unsafe.Sizeof(t)<<16 | 'U'<<8 | 2)
	n, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(s.fd), requestCode, uintptr(unsafe.Pointer(&t)))
	runtime.KeepAlive(b)
	if e == syscall.ETIMEDOUT {
		return nil, ErrNoReply
	}
	if e != 0 {
		return nil, fmt.Errorf("read USB bulk endpoint: %w", e)
	}
	if n > uintptr(size) {
		return nil, errors.New("USB bulk reply exceeds its buffer")
	}
	return b[:n], nil
}

func (s *usbDevice) Close() error {
	var err error
	if s.claimed {
		_, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(s.fd), 2<<30|4<<16|'U'<<8|16, uintptr(unsafe.Pointer(&s.interfaceNumber)))
		if e != 0 {
			err = fmt.Errorf("release USB interface: %w", e)
		}
		s.claimed = false
	}
	return errors.Join(err, syscall.Close(s.fd))
}
