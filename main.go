// SPDX-License-Identifier: LicenseRef-BOPOHA-NonCommercial
package main

import (
	"bpi-m4-usb-recovery/internal/usb"
	"os"
)

func main() { os.Exit(usb.Run(os.Args[1:], os.Stdout, os.Stderr)) }
