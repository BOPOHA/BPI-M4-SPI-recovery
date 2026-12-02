// SPDX-License-Identifier: LicenseRef-BOPOHA-NonCommercial
package usb

import (
	"fmt"
	"io"
	"time"
)

// Read only the reply to an earlier SPI transfer. Do not send another command
// or change DDR state when a host timeout leaves the ROM program loop active.
func WaitSPIResult(d Device, out io.Writer) error {
	return withRAMInterface(d, 10*time.Second, func(s *usbDevice, i Interface) error {
		return readPendingSPIResult(s, i, out)
	})
}

func readPendingSPIResult(s spiSession, i Interface, out io.Writer) error {
	fmt.Fprintln(out, "Wait for the pending SPI reply. Read USB bulk IN only. No RAM or flash command.")
	reply, err := s.readSPIStatus(i.In, spiWaitTimeout)
	if err != nil {
		return err
	}
	status, err := statusReply(reply)
	if err != nil {
		return err
	}
	if status != 0 {
		return fmt.Errorf("pending SPI reply: ROM status %d", status)
	}
	fmt.Fprintln(out, "The pending SPI transfer returned ROM status 0.")
	fmt.Fprintln(out, "SPI readback was not performed. A UART boot test must confirm recovery.")
	return nil
}
