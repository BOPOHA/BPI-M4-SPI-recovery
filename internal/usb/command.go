// SPDX-License-Identifier: BSD-3-Clause
package usb

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"time"
)

const usage = `Usage: bpi-m4-usb-recovery prepare --output NEW_DIR [--profile bopoha|stock]
       bpi-m4-usb-recovery build --work DIR [--profile bopoha|stock]
       bpi-m4-usb-recovery flash --stage DIR [--write --device PATH]
       bpi-m4-usb-recovery list
       bpi-m4-usb-recovery probe [--device /dev/bus/usb/BBB/DDD] [--timeout 2s]
       bpi-m4-usb-recovery image-check --image FILE --header-key FILE --sha256 HASH
       bpi-m4-usb-recovery prepare-install --help
       bpi-m4-usb-recovery install --help
       bpi-m4-usb-recovery restore --help
       bpi-m4-usb-recovery wait-spi --device /dev/bus/usb/BBB/DDD
       bpi-m4-usb-recovery --version
prepare: download checked inputs and build a public-file SPI image. No board access.
build: build stock or bopoha SPI from local inputs. No board access.
flash: check the prepared stage. Add --write to program the complete SPI chip.
list: identify Realtek 0bda:1195 devices. Do not print serial numbers.
probe: read standard USB descriptors. No RAM or flash write.
image-check: check a local SPI image. No USB or board operation.
prepare-install: build an image from public vendor files. Local files only.
install: check a public-component image. Add --write to erase and program SPI.
restore: check a full SPI restore plan. Add --write to erase and program SPI.
wait-spi: read a pending SPI reply. No RAM or flash command.
eMMC writes and USB SPI readback are not supported.
Exit status 2: the pending SPI reply did not arrive. Keep board power connected.
`

func Run(args []string, out, errout io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "prepare":
			return runWorkflowBuild(args[1:], out, errout, true)
		case "build":
			return runWorkflowBuild(args[1:], out, errout, false)
		case "flash":
			return runFlash(args[1:], out, errout)
		}
	}
	if len(args) > 0 && args[0] == "prepare-install" {
		return runPrepareInstall(args[1:], out, errout)
	}
	if len(args) > 0 && args[0] == "install" {
		return runSPIProgram(args[1:], out, errout, true)
	}
	if len(args) > 0 && args[0] == "restore" {
		return runRestore(args[1:], out, errout)
	}
	if len(args) > 0 && args[0] == "image-check" {
		return runImageCheck(args[1:], out, errout)
	}
	if len(args) == 0 || len(args) == 1 && (args[0] == "--help" || args[0] == "help" || args[0] == "-h") {
		fmt.Fprint(out, usage)
		return 0
	}
	command := args[0]
	if command != "list" && command != "probe" && command != "wait-spi" {
		fmt.Fprint(errout, usage)
		return 1
	}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(errout)
	var path string
	timeout := 2 * time.Second
	if command != "list" {
		fs.StringVar(&path, "device", "", "select the current USB device path")
	}
	if command == "probe" {
		fs.DurationVar(&timeout, "timeout", timeout, "USB timeout, from 1 ms to 10 seconds")
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}
	if fs.NArg() != 0 || timeout < time.Millisecond || timeout > 10*time.Second || command == "wait-spi" && path == "" {
		fmt.Fprint(errout, usage)
		return 1
	}
	devices, err := List("/sys/bus/usb/devices")
	if err == nil && len(devices) == 0 {
		err = errors.New("no Realtek 0bda:1195 USB device found")
	}
	if err != nil {
		fmt.Fprintln(errout, "bpi-m4-usb-recovery:", err)
		return 1
	}
	if command == "list" {
		for _, d := range devices {
			fmt.Fprintf(out, "0bda:1195 %s\n", d.Path)
		}
		return 0
	}
	var selected *Device
	for i := range devices {
		if path != "" && devices[i].Path == path || path == "" && len(devices) == 1 {
			selected = &devices[i]
		}
	}
	if selected == nil {
		fmt.Fprintln(errout, "bpi-m4-usb-recovery: select one listed device with --device PATH")
		return 1
	}
	fmt.Fprintf(out, "USB: 0bda:1195 %s\n", selected.Path)
	if command == "wait-spi" {
		err = WaitSPIResult(*selected, out)
	} else {
		err = Probe(*selected, timeout, out)
	}
	if err != nil {
		return reportCommandError(command, err, out, errout)
	}
	if command == "probe" {
		fmt.Fprintln(out, "USB probe passed. No Realtek command was sent.")
	}
	return 0
}

func reportCommandError(command string, err error, out, errout io.Writer) int {
	fmt.Fprintln(errout, "bpi-m4-usb-recovery:", err)
	if !errors.Is(err, ErrNoReply) {
		return 1
	}
	if command == "wait-spi" {
		fmt.Fprintln(out, "The SPI reply has not arrived. The board can still be programming. Keep board power connected.")
	} else {
		fmt.Fprintln(out, "No Realtek command was sent. A timeout does not confirm a protocol failure.")
	}
	fmt.Fprintln(out, "This operation did not write SPI flash or eMMC.")
	return 2
}
