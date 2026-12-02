// SPDX-License-Identifier: LicenseRef-BOPOHA-NonCommercial
package usb

import (
	"bytes"
	"testing"
)

func TestRejectResearchCommandsAndInvalidOptionsBeforeUSBAccess(t *testing.T) {
	for _, args := range [][]string{
		{"ddr"}, {"ram-status"}, {"memory-probe"}, {"reset"},
		{"probe", "--listen"}, {"probe", "--settings", "unused"},
		{"probe", "--timeout", "0s"}, {"probe", "--timeout", "11s"},
		{"list", "--device", "unused"}, {"wait-spi"},
		{"wait-spi", "--device", "unused", "--timeout", "1s"},
	} {
		var out, errout bytes.Buffer
		if Run(args, &out, &errout) != 1 || out.Len() != 0 {
			t.Fatalf("invalid command was accepted: %v", args)
		}
	}
}
