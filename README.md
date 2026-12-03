# BPI-M4 SPI programming through USB

Use `bpi-m4-usb-recovery` on a Linux computer to install BOPOHA SPI,
update its loader, or restore a saved complete image through Realtek USB rescue.
The board does not need Linux or an SD card during programming.
Use it on a BPI-M4 with **2 GiB DDR4 RAM** and a 16 MiB NOR chip.
Other RAM variants and eMMC writes are not supported.

Version **1.1.2 or later** supplies `prepare`, `build`, and `flash`.
`prepare` downloads checked public vendor files and the latest signed BOPOHA
firmware RPM, then builds a complete image. `build` selects a `stock` or
`bopoha` loader from local inputs. `flash` checks and programs that stage.
No board backup is required. These images erase the factory area.
The existing `restore` command preserves data from a saved board image.
USB SPI readback is not available.

**The public-file BOPOHA USB write passed on the 2 GiB DDR4 board.**
With SW2 at 1 and UBOOT KEY held during power-on, the ROM initialized the
16 MiB Winbond NOR chip and completed the full image transfer with final USB
status 0. The CLI exited successfully without UART input. After power-on
with SW2 at 0, U-Boot reported revision `d1ff8e73fd12` and 2 GiB RAM.
The SPI boot check passed without an SD card. The stock profile has passed host checks; its board boot is untested.
USB flash readback is not available.

The complete layout is specified in
[SPI image format](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/SPI-IMAGE-FORMAT.md).

## Install or update BOPOHA SPI

Use **CLI 1.1.2 or later** on a Fedora 45 computer. Have a USB data cable
and stable board power. No SD card, UART adapter, or board backup is required
to flash SPI. The public-file image erases the SPI factory area.

Install or upgrade the [host RPM](#install-the-host-rpm), then prepare the
latest firmware:

```sh
usb_work="$HOME/bpi-m4-spi-$(date +%Y%m%d-%H%M%S)"
bpi-m4-usb-recovery prepare --output "$usb_work"
```

Download, extraction, checks, and image assembly are automatic.
Use a new directory for each later update.

Enter USB rescue:

1. Disconnect board power and USB. Remove the SD card.
2. Set **SW2 to 1**. Hold **UBOOT KEY**.
3. Connect the board USB device port to the computer. Supply board power.
4. Release the key. Keep SW2 at 1 until programming completes.

Get the current device path:

```sh
bpi-m4-usb-recovery list
```

Require Realtek `0bda:1195`. Replace the placeholder with its current path:

```sh
usb_device='/dev/bus/usb/BBB/DDD'
bpi-m4-usb-recovery flash --stage "$usb_work/bopoha" \
  --write --key-rescue --device "$usb_device"
```

`--key-rescue` confirms the entry steps above. The CLI checks the files,
sets up RAM, and programs all SPI. No UART input is required.
Keep power and USB connected. Wait for this message and successful exit:

```text
The ROM returned status 0 for the complete SPI transfer.
```

Then power off. Set **SW2 to 0**, insert the matching BOPOHA SD card,
disconnect USB data, and boot without holding a key. Check Linux login.
For the next update, repeat this procedure with a new work directory.

See [USB SPI installation](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/USB-SPI-INSTALL.md)
for host setup and timeout instructions.

## Optional profiles and reference

These are not required for a normal BOPOHA update.
`flash --stage DIR` without write options checks local files only.
The write command performs those checks automatically.

Use `build --work "$usb_work" --profile stock` for the stock vendor loader.
Its stage is `$usb_work/stock`. Stock uses the original two-stage SD boot
path. Its board boot is untested. Neither profile installs Linux.
For a stock-only download, use `prepare --profile stock --output NEW_DIR`.

Use the [USB reference](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/USB-SPI-REFERENCE.md)
for a same-board backup restore, boot mode details, and failed test records.
`prepare-install` and `install` are available for manual inputs.

The board initializes SPI, then erases and programs all 16 MiB.
This optional UART view shows the operation inside the board:

![SPI initialization, chip erase, and image programming](https://raw.githubusercontent.com/BOPOHA/BPI-M4-SPI/main/docs/images/usb-spi-programming.png)

The CLI detects completion through USB. UART is not required.

## Names

| Item | Name to use |
| --- | --- |
| Repository | `BPI-M4-SPI-recovery` |
| Fedora RPM | `bpi-m4-spi-recovery` |
| Host command | `bpi-m4-usb-recovery` |

These are the existing names. Use the RPM name for package installation
and the command name in the terminal. The tool supports SPI installation,
updates, and recovery. eMMC writes are not supported.

## Install the host RPM

Use Fedora 45 on an x86_64 or aarch64 recovery computer.
Run these installation commands manually in your host terminal:

```sh
sudo dnf copr enable vorona/bpi-m4
sudo dnf install bpi-m4-spi-recovery
bpi-m4-usb-recovery --version
```

To get the latest published host tool, run this command manually:

```sh
sudo dnf upgrade --refresh bpi-m4-spi-recovery
```

The RPM installs `/usr/bin/bpi-m4-usb-recovery` and
`/usr/lib/udev/rules.d/99-bpi-m4-spi-recovery.rules`.
Installation does not send USB commands or program SPI.
The package contains no vendor firmware, DDR file, header key, or board image.
Reconnect the rescue device after installation so that the rule applies.

The rule grants read and write access to the active local user through
systemd-logind and `uaccess`. It matches only USB `0bda:1195` and keeps
`power/control` at `on`. It replaces queued udev run actions with the
`uaccess` builtin, so queued TLP actions do not suspend this rescue device.
It contains no user name. An SSH-only session does not receive a local-seat ACL;
an administrator must grant device access manually in that case.

## Build and maintain

COPR builds the RPM from Git `main`:

```sh
make configure
make build
```

Commit and push before `make build`. Both Fedora 45 chroots are selected:
`fedora-45-x86_64` and `fedora-45-aarch64`, in `vorona/bpi-m4`.
The package uses `packaging/bpi-m4-spi-recovery.spec` and source method
`make_srpm`. The source worker uses `.copr/Makefile` to create the SRPM.
Do not run that source-worker Makefile on the host or upload a local SRPM.
Native workers build and check each executable and the installed udev rule.

For local development, use Go 1.26 or later on 64-bit Linux:

```sh
make test
make tools
./bin/bpi-m4-usb-recovery --help
```

No external Go packages, C libraries, or firmware files are needed to build.
`bin/` contains the local executable and required license notices.
`make clean` removes only `bin/`. It keeps source files and external backups.
Use `./bin/bpi-m4-usb-recovery` instead of `bpi-m4-usb-recovery` for a local build.

## Commands

| Command | Operation |
| --- | --- |
| `--version` | Show the installed CLI version. |
| `list` | Read sysfs and list Realtek `0bda:1195` device paths. |
| `probe [--device PATH] [--timeout 2s]` | Read standard USB descriptors. No RAM or flash write. |
| `image-check --image FILE --header-key FILE --sha256 HASH` | Check a local complete SPI image. No board access. |
| `prepare --output NEW_DIR [--profile bopoha\|stock]` | Download checked public inputs and build a complete stage. No board access. |
| `build --work DIR --profile stock` | Build the stock loader stage from local inputs. No board access. |
| `flash --stage DIR` | Check all stage files and the complete image. No board access. |
| `flash --stage DIR --write --key-rescue --device PATH` | Set up RAM, then erase and program all SPI. |
| `prepare-install --help` | Show public-file image preparation arguments. |
| `prepare-install ...` | Build an image from checked public components and packed BOPOHA U-Boot. Local files only. |
| `install ...` | Check a public-file image and an erased factory area. No board access. |
| `install ... --write --key-rescue --device PATH` | Set up RAM, then erase and program all SPI. No backup required. |
| `restore --help` | Show the restore arguments. |
| `restore ...` | Check files and print the plan. No board access. |
| `restore ... --write --key-rescue --device PATH` | Load DDR settings into RAM, then erase and program all SPI. |
| `wait-spi --device PATH` | Read a pending SPI reply. No RAM or flash command. |

Use the current USB path from `list`. Device paths change after reconnect.
The RPM rule grants local user access and disables USB autosuspend.
The CLI does not run privileged commands. For an SSH-only host session,
an administrator must grant access in a separate terminal.
Do not run `probe` after DDR setup or during SPI programming.

Exit status `0` means that the command completed. Exit status `1` means
that a check or operation failed. Exit status `2` means that `wait-spi`
did not receive the pending reply. Keep board power connected in this case.

## Restore inputs

Keep these private files outside the source directory:

- A trusted complete 16 MiB recovery image and its known SHA256.
- A trusted complete original backup from the same board and its known SHA256.
- The 16-byte SPI header key.
- The original `hw_setting_2DDR4_2GB_2400.bin` DDR settings file.

Get the unchanged DDR file from
[BPI-M4-binaries](https://github.com/BOPOHA/BPI-M4-binaries):

```sh
curl -fL 'https://raw.githubusercontent.com/BOPOHA/BPI-M4-binaries/6b0a06034712882ef07b4d4d40c75751b08f5f30/vendor/bpi-m4/hw_setting_2DDR4_2GB_2400.bin' \
  -o hw_setting_2DDR4_2GB_2400.bin
```

The upstream source is the
[BPI-M4 USB tool archive](https://download.banana-pi.dev/d/3ebbfa04265d4dddb81b/files/?p=%2FTools%2Fimage_download_tools%2Fm4_android_usb_download_tool.zip&dl=1).
It must have 3112 bytes and SHA256
`dd5ce8f46ca211d387151f17a380008ae7b1854ea6c17ce35b369ed97386f2b1`.
The CLI checks this fixed file before USB access.
Get the header key from the matching firmware package or your saved recovery set.

The CLI checks both full-image hashes, encrypted headers, record bounds,
and U-Boot SHA256 padding and digest. ROM, board parameters, DDR records,
FSBL records, and factory data must match the backup.
A raw U-Boot component is not a complete recovery image.

## Restore SPI from a saved board image and boot from SD

1. Check the local restore plan. Replace each file and hash placeholder.

```sh
bpi-m4-usb-recovery restore \
  --image IMAGE --sha256 IMAGE_SHA256 \
  --backup BACKUP --backup-sha256 BACKUP_SHA256 \
  --header-key KEY --settings hw_setting_2DDR4_2GB_2400.bin \
  --ram-gib 2
```

2. Use the [key entry procedure](#install-or-update-bopoha-spi). Run `list` to get the
   current device path. UART is optional.
3. Run the same restore command with `--write --key-rescue --device PATH` added.
   This command can erase the complete SPI chip. Keep power connected.
4. Wait for the final USB reply. The CLI allows 15 minutes for that reply.
   Do not reset, disconnect power, or repeat the write after a final timeout.
   Use `wait-spi --device PATH` to read a pending reply.
5. After programming completes, power off. Insert the prepared SD card.
   Keep SW2 at 0. Disconnect USB data and power on. Check Linux login to
   confirm boot from SD. Use a display, network login, or optional UART.

The USB operation programs the complete chip. It does not use the Linux
updater's changed-block method.
The CLI stops on failed transfers. It does not retry writes or reset USB.
ROM status `0` does not prove that flash data are correct. USB readback
was not performed. The UART boot test confirms that the restored boot
chain works.

## Source and checks

`main.go` is the entry point. `internal/usb` contains the CLI, image checks,
DDR setup, USB transport, public install checks, and SPI restore code.
Tests use files and fake USB sessions. `make test` does not access a board.
Run it after changes to image checks, command frames, or transfer order.
The RPM checks also test the packaged CLI with synthetic images and
verify the installed udev rule. No check accesses a board.
Optional public-file integration tests use
`BPI_M4_PUBLIC_VENDOR_DIR` and `BPI_M4_PUBLIC_LOADER`. Set them to the vendor
directory and packed BOPOHA loader, then run `make test`. They check actual
image assembly and reject changed boot components, loader data, and factory data.
Keep private images, keys, logs, and build output outside source releases.

## Repositories

| Repository | Product |
| --- | --- |
| [COPR](https://github.com/BOPOHA/BPI-M4-COPR) | Kernel, initramfs, board support, and optional Media packages. |
| [IMAGE](https://github.com/BOPOHA/BPI-M4-IMAGE) | Fedora SD image from published RPMs. |
| [SPI](https://github.com/BOPOHA/BPI-M4-SPI) | SPI firmware and programming instructions. |
| [SPI-tools](https://github.com/BOPOHA/BPI-M4-SPI-tools) | Linux MTD updates and image preparation from files. |
| [SPI-recovery](https://github.com/BOPOHA/BPI-M4-SPI-recovery) | SPI installation, updates, and recovery through USB. |
| [binaries](https://github.com/BOPOHA/BPI-M4-binaries) | Vendor recovery inputs and source records. |

## License

BOPOHA code uses [BSD 3-Clause](LICENSE). Commercial use is permitted.
Keep the copyright notice, license terms, and disclaimer with source and binary copies.
The USB protocol reference keeps its MIT notice in
`licenses/RTD-USB-Flasher-MIT.txt`. Go runtime terms remain in
`licenses/Go-LICENSE.txt` and `licenses/Go-PATENTS.txt`.
These terms do not license vendor images, header keys, or DDR files.
Distribute the required license notices with the executable.
