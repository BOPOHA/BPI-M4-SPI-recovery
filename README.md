# BPI-M4 SPI recovery

One static Go CLI restores SPI through the Realtek USB rescue interface.
Use it on a BPI-M4 with **2 GiB DDR4 RAM** and a 16 MiB NOR chip.
SPI restoration and Fedora boot from SD passed on this board variant.
Other RAM variants are not supported. eMMC support is deferred.

The tool needs a trusted complete SPI image and an original backup from
the same board. USB SPI readback is not available. The tool cannot make a
new backup from a board that cannot boot.

## Build

Use Go 1.26 or later on 64-bit Linux. Build locally. Do not use COPR.
No external Go packages, C libraries, or firmware files are needed to build.

```sh
make test
make build
./bin/bpi-m4-usb-recovery --help
```

`bin/` contains the executable and required license notices.
`make clean` removes only `bin/`. It keeps source files and external backups.

## Commands

| Command | Operation |
| --- | --- |
| `list` | Read sysfs and list Realtek `0bda:1195` device paths. |
| `probe [--device PATH] [--timeout 2s]` | Read standard USB descriptors. No RAM or flash write. |
| `image-check --image FILE --header-key FILE --sha256 HASH` | Check a local complete SPI image. No board access. |
| `restore --help` | Show the restore arguments. |
| `restore ...` | Check files and print the plan. No board access. |
| `restore ... --write --device PATH` | Load DDR settings into RAM, then erase and program all SPI. |
| `wait-spi --device PATH` | Read a pending SPI reply. No RAM or flash command. |

Use the current USB path from `list`. Device paths change after reconnect.
Grant USB access in your host terminal. The CLI does not run privileged
commands. Disable USB autosuspend for this device before a restore.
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
./bin/bpi-m4-usb-recovery restore \
  --image IMAGE --sha256 IMAGE_SHA256 \
  --backup BACKUP --backup-sha256 BACKUP_SHA256 \
  --header-key KEY --settings hw_setting_2DDR4_2GB_2400.bin \
  --ram-gib 2
```

2. Disconnect board power and USB. Set **SW2 to 0** for SPI/Linux boot.
   Remove the SD card. Connect UART at 115200 baud, 8N1.
   Reconnect in USB rescue mode. Run `list` to get the current device path.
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

The CLI stops on failed transfers. It does not retry writes or reset USB.
ROM status `0` does not prove that flash data are correct. USB readback
was not performed. The UART boot test confirms that the restored boot
chain works.

## Maintain

`main.go` is the entry point. `internal/usb` contains the CLI, image checks,
DDR setup, USB transport, and SPI restore code. Tests use files and fake
USB sessions. `make test` does not access a board.
Run it after changes to image checks, command frames, or transfer order.
Keep private images, keys, logs, and build output outside source releases.

## License

BOPOHA code is free for **non-commercial use only** under [LICENSE](LICENSE).
Commercial use needs prior written permission. This is a source-available
license. MIT and Go material keep their own terms in `licenses/`.
Distribute the license notices with the executable.
