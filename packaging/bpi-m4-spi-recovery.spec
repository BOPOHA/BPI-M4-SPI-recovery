%global debug_package %{nil}
%global _build_id_links none
%global _binary_payload w9.gzdio
%global _buildshell /bin/bash

Name: bpi-m4-spi-recovery
Version: 1.1.2
Source99: source-revision
%global source_revision %(cat %{SOURCE99} 2>/dev/null || printf unknown)
Release: 1.git%{source_revision}%{?dist}
Summary: USB SPI installation and recovery for the Banana Pi M4
License: BSD-3-Clause AND MIT
URL: https://github.com/BOPOHA/BPI-M4-SPI-recovery
Source0: bpi-m4-spi-recovery.tar.gz
ExclusiveArch: x86_64 aarch64
BuildRequires: golang >= 1.26
BuildRequires: make
BuildRequires: binutils
BuildRequires: coreutils
BuildRequires: systemd-rpm-macros
BuildRequires: systemd-udev
Requires: dnf5
Requires: dnf5-plugins
Requires: rpm
Requires: ca-certificates
Requires: systemd-udev

%description
One static Go command for USB SPI installation and recovery on the BPI-M4
with 2 GiB DDR4. Prepare downloads checked public vendor files and the latest
BOPOHA firmware RPM. Build selects the stock or BOPOHA SPI loader. Flash
programs the prepared image. No board backup is required for a public-file
image; its factory area is erased. The existing restore command preserves
saved board data. Public-file image boot still needs a board test.
The udev rule grants access to the active local user and disables USB
autosuspend for Realtek 0bda:1195. A write needs an explicit request and
key rescue confirmation. Installation does not access the board. No eMMC writes.

%prep
%setup -q -n bpi-m4-spi-recovery
[[ %{source_revision} =~ ^[0-9a-f]{12}$ ]]

%build
export CGO_ENABLED=0 GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off
go build -buildvcs=false -trimpath -ldflags='-s -w -X main.version=%{version}-%{release}' \
    -o bpi-m4-usb-recovery .
cp %{_licensedir}/golang/LICENSE Go-LICENSE
cp %{_licensedir}/golang/PATENTS Go-PATENTS

%install
install -Dpm0755 bpi-m4-usb-recovery "%{buildroot}%{_bindir}/bpi-m4-usb-recovery"
install -Dpm0644 packaging/99-bpi-m4-spi-recovery.rules \
    "%{buildroot}%{_udevrulesdir}/99-bpi-m4-spi-recovery.rules"

%check
set -euo pipefail
export LC_ALL=C CGO_ENABLED=0 GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off
tool="%{buildroot}%{_bindir}/bpi-m4-usb-recovery"
%ifarch x86_64
readelf -h "$tool" | grep -q 'Advanced Micro Devices X86-64'
%endif
%ifarch aarch64
readelf -h "$tool" | grep -q AArch64
%endif
! readelf -l "$tool" | grep -q INTERP
! readelf -d "$tool" | grep -q NEEDED
"$tool" --version
RECOVERY_TOOL="$tool" make test
udevadm verify "%{buildroot}%{_udevrulesdir}/99-bpi-m4-spi-recovery.rules"
printf 'PASS: native static CLI; image and transfer regressions; packaged CLI checks; udev rule syntax.\n'

%files
%license LICENSE licenses/RTD-USB-Flasher-MIT.txt Go-LICENSE Go-PATENTS
%doc README.md
%{_bindir}/bpi-m4-usb-recovery
%{_udevrulesdir}/99-bpi-m4-spi-recovery.rules

%changelog
* Thu Dec 03 2026 Anatolii Vorona <vorona.tolik@gmail.com> - 1.1.2-1
- Use SW2 at 1 and UBOOT KEY for forced USB entry.
- Keep UART optional for SPI programming.

* Thu Dec 03 2026 Anatolii Vorona <vorona.tolik@gmail.com> - 1.1.1-1
- Remove UART input from SPI writes.
- Require key rescue confirmation before USB access.

* Thu Dec 03 2026 Anatolii Vorona <vorona.tolik@gmail.com> - 1.1.0-1
- Download checked inputs and prepare complete public-file SPI images.
- Build stock or BOPOHA SPI and flash a checked stage without a board backup.
- Keep backup-based restoration and UART SPI confirmation.

* Wed Dec 02 2026 Anatolii Vorona <vorona.tolik@gmail.com> - 1.0-2
- Validate SPI record bounds and key setup errors.
- Use the canonical Go module path and versioned local builds.

* Wed Dec 02 2026 Anatolii Vorona <vorona.tolik@gmail.com> - 1.0-1
- Package the SPI recovery CLI and its USB access rule.
- Keep the active local user ACL when queued power actions are replaced.
- Build and check native x86_64 and aarch64 executables in COPR.
