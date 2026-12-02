// SPDX-License-Identifier: BSD-3-Clause
package main

import (
	"bpi-m4-usb-recovery/internal/usb"
	"fmt"
	"os"
)

var version = "development"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("bpi-m4-usb-recovery", version)
		return
	}
	os.Exit(usb.Run(os.Args[1:], os.Stdout, os.Stderr))
}
