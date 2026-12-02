// SPDX-License-Identifier: LicenseRef-BOPOHA-NonCommercial
package usb

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Device struct {
	Path          string
	Bus, Address  int
	Configuration byte
	sysfsPath     string
}

func List(root string) ([]Device, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("read USB sysfs: %w", err)
	}
	var found []Device
	for _, e := range entries {
		dir := filepath.Join(root, e.Name())
		v, err := os.ReadFile(filepath.Join(dir, "idVendor"))
		if err != nil || strings.TrimSpace(string(v)) != "0bda" {
			continue
		}
		p, err := os.ReadFile(filepath.Join(dir, "idProduct"))
		if err != nil || strings.TrimSpace(string(p)) != "1195" {
			continue
		}
		readNumber := func(name string, min, max int) (int, error) {
			b, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				return 0, err
			}
			n, err := strconv.Atoi(strings.TrimSpace(string(b)))
			if err != nil || n < min || n > max {
				return 0, fmt.Errorf("invalid USB %s", name)
			}
			return n, nil
		}
		bus, err := readNumber("busnum", 1, 999)
		if err != nil {
			return nil, err
		}
		address, err := readNumber("devnum", 1, 127)
		if err != nil {
			return nil, err
		}
		configuration, err := readNumber("bConfigurationValue", 0, 255)
		if err != nil {
			return nil, err
		}
		found = append(found, Device{
			Path: fmt.Sprintf("/dev/bus/usb/%03d/%03d", bus, address),
			Bus:  bus, Address: address, Configuration: byte(configuration), sysfsPath: dir,
		})
	}
	return found, nil
}

func checkPowerState(dir string) error {
	if dir == "" {
		return errors.New("USB sysfs path is missing")
	}
	control, err := os.ReadFile(filepath.Join(dir, "power/control"))
	if errors.Is(err, os.ErrNotExist) {
		return nil // The kernel can omit power controls when power management is disabled.
	}
	if err != nil {
		return fmt.Errorf("read USB power control: %w", err)
	}
	if strings.TrimSpace(string(control)) != "on" {
		return fmt.Errorf("USB autosuspend is enabled; set %s to on and reconnect before the probe", filepath.Join(dir, "power/control"))
	}
	status, err := os.ReadFile(filepath.Join(dir, "power/runtime_status"))
	if err != nil {
		return fmt.Errorf("read USB power status: %w", err)
	}
	if strings.TrimSpace(string(status)) != "active" {
		return errors.New("USB device is not active; reconnect before the probe")
	}
	return nil
}

type session interface {
	readControl(requestType, request byte, value, index uint16, size int) ([]byte, error)
	claim(number byte) error
	readBulk(endpoint byte, size int) ([]byte, error)
	Close() error
}

func readInterface(s session, active byte, out io.Writer) (Interface, error) {
	b, err := s.readControl(0x80, 6, 0x0100, 0, 18)
	if err != nil {
		return Interface{}, fmt.Errorf("read USB device descriptor: %w", err)
	}
	if err := checkDevice(b); err != nil {
		return Interface{}, err
	}
	fmt.Fprintln(out, "USB device descriptor request passed.")
	count := int(b[17])
	if active == 0 {
		return Interface{}, errors.New("Linux reports no active USB configuration")
	}
	var selected Interface
	matched := false
	for i := 0; i < count; i++ {
		value := uint16(0x0200 | i)
		header, err := s.readControl(0x80, 6, value, 0, 9)
		if err != nil {
			return Interface{}, fmt.Errorf("read USB configuration header: %w", err)
		}
		if len(header) != 9 || header[0] != 9 || header[1] != 2 {
			return Interface{}, errors.New("invalid USB configuration header")
		}
		if header[5] != active {
			continue
		}
		size := int(binary.LittleEndian.Uint16(header[2:]))
		if size < 9 {
			return Interface{}, errors.New("invalid USB configuration length")
		}
		b, err := s.readControl(0x80, 6, value, 0, size)
		if err != nil {
			return Interface{}, fmt.Errorf("read USB configuration: %w", err)
		}
		if len(b) != size || b[5] != active {
			return Interface{}, errors.New("USB configuration changed during the probe")
		}
		selected, err = selectInterface(b)
		if err != nil {
			return Interface{}, err
		}
		matched = true
		break
	}
	if !matched {
		return Interface{}, errors.New("active USB configuration descriptor was not found")
	}
	return selected, nil
}

func probeSession(s session, active byte, out io.Writer) error {
	selected, err := readInterface(s, active, out)
	if err != nil {
		return err
	}

	if err := s.claim(selected.Number); err != nil {
		return fmt.Errorf("claim USB interface %d: %w", selected.Number, err)
	}
	fmt.Fprintf(out, "USB control requests passed. Configuration %d, interface %d.\n", active, selected.Number)
	fmt.Fprintf(out, "Bulk IN 0x%02x (%d bytes), OUT 0x%02x (%d bytes).\n", selected.In, selected.InPacket, selected.Out, selected.OutPacket)
	return nil
}

func Probe(d Device, timeout time.Duration, out io.Writer) (err error) {
	// Check power before open. Linux can reset a USB device when it resumes.
	if err := checkPowerState(d.sysfsPath); err != nil {
		return err
	}
	s, err := openDevice(d, timeout)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	return probeSession(s, d.Configuration, out)
}
