// SPDX-License-Identifier: BSD-3-Clause
package main

import (
	"fmt"
	"os"

	"github.com/BOPOHA/BPI-M4-SPI-recovery/internal/usb"
)

var version = "dev"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("bpi-m4-usb-recovery", version)
		return
	}
	os.Exit(usb.Run(os.Args[1:], os.Stdout, os.Stderr))
}
