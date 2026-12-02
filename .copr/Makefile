# SPDX-License-Identifier: BSD-3-Clause
# Run only in COPR's Git source worker. Do not upload a local SRPM.
.PHONY: srpm
DNF ?= dnf
srpm:
	$(DNF) install -y rpm-build git-core tar gzip
	set -eu; recovery_source_dir=$$(mktemp -d); \
	trap 'rm -rf -- "$$recovery_source_dir"' EXIT; \
	git -c safe.directory="$(CURDIR)" archive --format=tar --prefix=bpi-m4-spi-recovery/ HEAD | gzip -n >"$$recovery_source_dir/bpi-m4-spi-recovery.tar.gz"; \
	git -c safe.directory="$(CURDIR)" rev-parse --short=12 HEAD >"$$recovery_source_dir/source-revision"; \
	rpmbuild -bs --nodeps --define "_sourcedir $$recovery_source_dir" --define "_srcrpmdir $(outdir)" "$(spec)"
