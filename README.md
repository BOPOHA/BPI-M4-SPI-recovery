# BPI-M4 SPI programming through USB

Use `bpi-m4-usb-recovery` on a Linux computer to install BOPOHA SPI,
update its loader, or restore a saved complete image through Realtek USB rescue.
The board does not need Linux or an SD card during programming.
The command is named `restore` for all three operations.
Use it on a BPI-M4 with **2 GiB DDR4 RAM** and a 16 MiB NOR chip.
SPI restoration and Fedora boot from SD passed on this board variant.
A separate test of first installation or a routine USB update has not been recorded.
Other RAM variants are not supported. eMMC support is deferred.

The tool needs a trusted complete SPI image and an original backup from
the same board. USB SPI readback is not available. The tool cannot make a
new backup from a board that cannot boot.
The complete image layout is specified in
[SPI image format](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/SPI-IMAGE-FORMAT.md).

## Install or update BOPOHA SPI

Follow [USB SPI installation, updates, and recovery](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/USB-SPI-INSTALL.md)
for the complete procedure on a laptop or another Linux computer.

1. Prepare the SD card with [BPI-M4-IMAGE](https://github.com/BOPOHA/BPI-M4-IMAGE).
   This writes the SD card. It does not program the board's SPI chip.
2. Save a complete backup from this board while it can boot.
   Use [Linux MTD preparation](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/SPI-INSTALL.md#program-bopoha-spi)
   or [UART capture](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/RECOVERY.md#capture-the-original-chip).
   USB SPI readback is not available.
3. Get the latest published `bpi-m4-spi` firmware and prepare a complete
   `TARGET.BIN` with `bpi-m4-spi prepare` or `prepare-files`.
   On an x86_64 laptop, use a host build of the file preparation command.
   The [USB guide](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/USB-SPI-INSTALL.md#download-the-latest-published-firmware)
   gives download, extraction, and preparation commands.
4. Check the local plan with `restore` below. Use `TARGET.BIN` as `--image`
   and the trusted backup from this board as `--backup`.
5. With SPI USB rescue available, remove the SD card and program SPI with
   `restore ... --write --device PATH`. Confirm SPI initialization through UART.
6. After programming completes, power off. Insert the prepared SD card,
   keep SW2 at 0, disconnect USB data, and test boot through UART.

To recover a failed loader, use a saved complete working image as `--image`
instead of a new target. The same checks and USB write procedure apply.
A firmware RPM contains a loader component, not a complete SPI image.
Do not give `uboot.bin` to `restore`.

**SW2 at 1 exposes USB rescue, but SPI programming in that mode is untested.**
A USB descriptor probe passed at SW2 position 1. It sent no Realtek command
and wrote no RAM or flash. The confirmed SPI write test used a failed board
with SW2 at 0, without the BOOT key held.
Removing an SD card alone does not establish rescue mode.
Use the [Linux MTD updater](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/SPI-INSTALL.md)
on a working board if SPI rescue is unavailable. Do not erase a working
loader to force rescue. SW2 position 1 is not part of this SPI procedure.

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
| `restore --help` | Show the restore arguments. |
| `restore ...` | Check files and print the plan. No board access. |
| `restore ... --write --device PATH` | Load DDR settings into RAM, then erase and program all SPI. |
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

## Restore SPI and boot from SD

1. Check the local restore plan. Replace each file and hash placeholder.

```sh
bpi-m4-usb-recovery restore \
  --image IMAGE --sha256 IMAGE_SHA256 \
  --backup BACKUP --backup-sha256 BACKUP_SHA256 \
  --header-key KEY --settings hw_setting_2DDR4_2GB_2400.bin \
  --ram-gib 2
```

2. Disconnect board power and USB. Set **SW2 to 0** for SPI/Linux boot.
   Remove the SD card. Connect UART at 115200 baud, 8N1.
   Connect the board's USB device connection and board power.
   The tested failed board entered rescue automatically with SW2 at 0.
   Run `list` to get the current device path. If no `0bda:1195` device appears,
   stop and check the cable, power, and rescue state. Do not change SW2 to 1.
3. Run the same restore command with `--write --device PATH` added.
   This command can erase the complete SPI chip. Keep power connected.
4. After the first chunk, check UART. It must show `start spi init.` and
   successful initialization of the 16 MiB NOR chip. Enter exactly
   `start spi init.` in the CLI terminal to continue. If UART shows
   `start emmc init.`, stop. Do not confirm the SPI prompt.
5. Wait for `W_S done.` on UART and the final USB reply. The CLI allows
   15 minutes for that reply. The ROM can continue programming after a
   host timeout. Do not reset, disconnect power, or repeat the write while
   UART shows progress. Use `wait-spi --device PATH` to read a pending reply.
6. After programming completes, power off. Insert the prepared SD card.
   Keep SW2 at 0. Disconnect USB data and power on. Check the UART login
   prompt to confirm boot from SD.

The USB operation programs the complete chip. It does not use the Linux
updater's changed-block method.
The CLI stops on failed transfers. It does not retry writes or reset USB.
ROM status `0` does not prove that flash data are correct. USB readback
was not performed. The UART boot test confirms that the restored boot
chain works.

## Source and checks

`main.go` is the entry point. `internal/usb` contains the CLI, image checks,
DDR setup, USB transport, and SPI restore code. Tests use files and fake
USB sessions. `make test` does not access a board.
Run it after changes to image checks, command frames, or transfer order.
The RPM checks also test the packaged CLI with synthetic images and
verify the installed udev rule. No check accesses a board.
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
