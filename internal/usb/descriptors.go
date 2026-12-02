// SPDX-License-Identifier: LicenseRef-BOPOHA-NonCommercial
package usb

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const vendorID, productID = 0x0bda, 0x1195

type Interface struct {
	Number, In, Out     byte
	InPacket, OutPacket uint16
}

func checkDevice(b []byte) error {
	if len(b) != 18 {
		return fmt.Errorf("invalid USB device descriptor length: %d bytes; need 18", len(b))
	}
	if b[0] != 18 || b[1] != 1 {
		return fmt.Errorf("invalid USB device descriptor header: length %d, type %d", b[0], b[1])
	}
	if binary.LittleEndian.Uint16(b[8:]) != vendorID || binary.LittleEndian.Uint16(b[10:]) != productID {
		return errors.New("USB device is not Realtek 0bda:1195")
	}
	if b[17] == 0 || b[17] > 8 {
		return errors.New("invalid USB configuration count")
	}
	return nil
}

// Select endpoints from one interface and alternate setting. Do not combine
// endpoints from different alternate settings.
func selectInterface(b []byte) (Interface, error) {
	var zero Interface
	if len(b) < 9 || b[0] != 9 || b[1] != 2 || int(binary.LittleEndian.Uint16(b[2:])) != len(b) {
		return zero, errors.New("invalid USB configuration descriptor")
	}
	var choices []Interface
	var current Interface
	var eligible bool
	var endpoints, expected int
	finish := func() error {
		if !eligible {
			return nil
		}
		if endpoints != expected {
			return errors.New("USB endpoint count does not match the interface")
		}
		if current.In != 0 && current.Out != 0 {
			choices = append(choices, current)
		}
		return nil
	}
	for pos := 9; pos < len(b); {
		if len(b)-pos < 2 || b[pos] < 2 || int(b[pos]) > len(b)-pos {
			return zero, errors.New("truncated USB descriptor")
		}
		d := b[pos : pos+int(b[pos])]
		switch d[1] {
		case 4:
			if len(d) < 9 {
				return zero, errors.New("short USB interface descriptor")
			}
			if err := finish(); err != nil {
				return zero, err
			}
			current, endpoints, expected = Interface{Number: d[2]}, 0, int(d[4])
			eligible = d[3] == 0 && d[5] == 0xff
		case 5:
			if len(d) < 7 {
				return zero, errors.New("short USB endpoint descriptor")
			}
			if !eligible {
				break
			}
			endpoints++
			if d[3]&3 != 2 {
				break
			}
			packet := binary.LittleEndian.Uint16(d[4:])
			if d[2]&0x70 != 0 || d[2]&15 == 0 || packet == 0 || packet > 1024 || packet&(packet-1) != 0 {
				return zero, errors.New("invalid USB bulk endpoint")
			}
			if d[2]&0x80 != 0 {
				if current.In != 0 {
					return zero, errors.New("multiple USB bulk IN endpoints")
				}
				current.In, current.InPacket = d[2], packet
			} else {
				if current.Out != 0 {
					return zero, errors.New("multiple USB bulk OUT endpoints")
				}
				current.Out, current.OutPacket = d[2], packet
			}
		}
		pos += len(d)
	}
	if err := finish(); err != nil {
		return zero, err
	}
	if len(choices) != 1 {
		return zero, fmt.Errorf("need one vendor USB interface with a bulk pair; found %d", len(choices))
	}
	return choices[0], nil
}

func statusReply(b []byte) (byte, error) {
	if len(b) != 50 {
		return 0, fmt.Errorf("need a 50-byte USB status reply; received %d bytes", len(b))
	}
	if binary.LittleEndian.Uint32(b) != 0x53425355 || binary.LittleEndian.Uint32(b[4:]) != 0x12345678 {
		return 0, errors.New("USB reply has an unknown signature or tag")
	}
	if b[13] > 6 {
		return 0, fmt.Errorf("USB reply has an unknown status: %d", b[13])
	}
	return b[13], nil
}
