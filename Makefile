.DEFAULT_GOAL := help
GO ?= go
VERSION ?= dev
COPR_CLI ?= copr-cli
PROJECT := vorona/bpi-m4
PACKAGE := bpi-m4-spi-recovery
export CGO_ENABLED := 0
export GOTOOLCHAIN := local
export GOPROXY := off
export GOSUMDB := off
.PHONY: help tools test configure build clean

help:
	@echo 'make tools; make test; make configure; make build; make clean'
	@echo 'Local Go CLI: bin/bpi-m4-usb-recovery. RPM: native COPR Git builds.'

tools:
	mkdir -p bin/licenses
	$(GO) build -buildvcs=false -trimpath -ldflags='-s -w -X main.version=$(VERSION)' -o bin/bpi-m4-usb-recovery .
	cp LICENSE bin/LICENSE
	cp licenses/*.txt bin/licenses/

test:
	$(GO) vet ./...
	$(GO) test ./...

configure:
	@set -eu; registered=$$("$(COPR_CLI)" list-package-names "$(PROJECT)"); \
	action=add-package-scm; \
	if printf '%s\n' "$$registered" | grep -Fxq "$(PACKAGE)"; then action=edit-package-scm; fi; \
	"$(COPR_CLI)" "$$action" --clone-url https://github.com/BOPOHA/BPI-M4-SPI-recovery.git \
	  --commit main --spec packaging/bpi-m4-spi-recovery.spec --method make_srpm \
	  --name "$(PACKAGE)" --webhook-rebuild off "$(PROJECT)"

build:
	"$(COPR_CLI)" build-package --nowait -r fedora-45-x86_64 -r fedora-45-aarch64 \
	  --name "$(PACKAGE)" "$(PROJECT)"

# Remove only local build output. Keep source, licenses, and external backups.
clean:
	rm -rf -- bin
