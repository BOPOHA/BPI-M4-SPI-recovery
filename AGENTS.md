# Writing

Use ASD-STE100 Simplified Technical English in replies, documentation,
code comments, command messages, and commit or release text. Keep code
identifiers, commands, URLs, and quoted license text exact.

# Host and board access

- Never run `sudo` or start an authentication prompt.
- The user runs privileged host commands manually. Give the exact command
  and its purpose. Wait for the user to confirm completion.
- SD-card writes are manual. Never execute a command that flashes an SD card.
- Build and test the Go CLI locally for development.
- Build RPMs in COPR from Git main with make_srpm. Do not upload a local SRPM.
- Do not change or commit USB recovery code in `BPI-M4-SPI-tools`.
- Keep board data private. Do not print serial numbers, MAC addresses,
  eMMC identifiers, or flash contents.
- State whether each board operation reads USB descriptors, writes RAM,
  reads flash, or writes flash. A RAM write is not a flash write.

# Recovery scope

Restore SPI so that the board can boot from an SD card.
eMMC boot and write support are deferred. Do not write eMMC.
