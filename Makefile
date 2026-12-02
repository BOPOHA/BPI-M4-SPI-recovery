.DEFAULT_GOAL := help
GO ?= go
export CGO_ENABLED := 0
export GOTOOLCHAIN := local
export GOPROXY := off
export GOSUMDB := off
.PHONY: help build test clean

help:
	@echo 'make build; make test; make clean'
	@echo 'Build locally on 64-bit Linux. Output: bin/bpi-m4-usb-recovery.'

build:
	mkdir -p bin/licenses
	$(GO) build -buildvcs=false -trimpath -ldflags='-s -w' -o bin/bpi-m4-usb-recovery .
	cp LICENSE bin/LICENSE
	cp licenses/*.txt bin/licenses/

test:
	$(GO) vet ./...
	$(GO) test ./...

# Remove only build output. Keep source, license files, and external backups.
clean:
	rm -rf -- bin
