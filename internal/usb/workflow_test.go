// SPDX-License-Identifier: BSD-3-Clause
package usb

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestVendorDownloadRejectsHTTPSizeAndHashFailures(t *testing.T) {
	data := []byte("checked input")
	for _, tc := range []struct {
		status int
		body   []byte
		valid  bool
	}{{200, data, true}, {404, data, false}, {200, data[:4], false}, {200, append(bytes.Clone(data), 'x'), false}, {200, bytes.Repeat([]byte{'x'}, len(data)), false}} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); w.Write(tc.body) }))
		target := filepath.Join(t.TempDir(), "vendor")
		err := downloadVendor(server.Client(), server.URL, target, publicComponent{"vendor", len(data), imageHash(data)})
		server.Close()
		if (err == nil) != tc.valid {
			t.Fatalf("status %d: %v", tc.status, err)
		}
		if !tc.valid {
			if _, err := os.Stat(target); !os.IsNotExist(err) {
				t.Fatal("failed download created a vendor file")
			}
		}
	}
}

func cpioEntry(name string, data []byte, mode int) []byte {
	header := fmt.Sprintf("070701%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x", 0, mode, 0, 0, 1, 0, len(data), 0, 0, 0, 0, len(name)+1, 0)
	out := append([]byte(header), []byte(name)...)
	out = append(out, 0)
	for len(out)%4 != 0 {
		out = append(out, 0)
	}
	out = append(out, data...)
	for len(out)%4 != 0 {
		out = append(out, 0)
	}
	return out
}

func firmwareArchive() []byte {
	archive := []byte{}
	sums := ""
	for name := range firmwarePaths() {
		if strings.HasSuffix(name, "/SHA256SUMS") {
			continue
		}
		data := []byte("loader")
		if strings.HasSuffix(name, "/header-key.bin") {
			data = bytes.Repeat([]byte{0x42}, 16)
		}
		archive = append(archive, cpioEntry("./"+name, data, 0100644)...)
		sums += imageHash(data) + "  ./" + name + "\n"
	}
	archive = append(archive, cpioEntry("./usr/lib/bpi-m4/spi/SHA256SUMS", []byte(sums), 0100644)...)
	return archive
}

func TestFirmwareExtractorChecksFilesAndDoesNotExtractOtherPaths(t *testing.T) {
	base := firmwareArchive()
	archive := append(bytes.Clone(base), cpioEntry("../../outside", []byte("unwanted"), 0100644)...)
	archive = append(archive, cpioEntry("TRAILER!!!", nil, 0)...)
	files, err := extractFirmwareCPIO(archive)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(firmwarePaths()) || files["../../outside"] != nil {
		t.Fatal("extracted an unselected path")
	}
	for _, extra := range [][]byte{cpioEntry(firmwareDir+"/uboot.bin", []byte("duplicate"), 0100644), cpioEntry(firmwareDir+"/header-key.bin", []byte("link"), 0120777)} {
		bad := append(bytes.Clone(base), extra...)
		bad = append(bad, cpioEntry("TRAILER!!!", nil, 0)...)
		if _, err := extractFirmwareCPIO(bad); err == nil {
			t.Fatal("accepted duplicate or nonregular input")
		}
	}
	for _, bad := range [][]byte{archive[:100], archive[:len(base)-10], append([]byte("070702"), archive[6:]...)} {
		if _, err := extractFirmwareCPIO(bad); err == nil {
			t.Fatal("accepted an invalid archive")
		}
	}
	bad := bytes.Replace(archive, []byte("loader"), []byte("badder"), 1)
	if _, err := extractFirmwareCPIO(bad); err == nil {
		t.Fatal("accepted a failed firmware checksum")
	}
}

func TestPreparedProfilesAndFlashChecksWithPublicFiles(t *testing.T) {
	vendor := os.Getenv("BPI_M4_PUBLIC_VENDOR_DIR")
	loader := os.Getenv("BPI_M4_PUBLIC_LOADER")
	if vendor == "" || loader == "" {
		t.Skip("public fixture paths are not set")
	}
	work := t.TempDir()
	if err := os.Mkdir(filepath.Join(work, "vendor"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, c := range append(append([]publicComponent{}, installComponents...), publicComponent{"u-boot-bpi-m4.bin", 551808, stockRawHash}, publicComponent{"hw_setting_2DDR4_2GB_2400.bin", settingsSize, settingsHash}) {
		data, err := os.ReadFile(filepath.Join(vendor, c.name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, "vendor", c.name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(work, "root", firmwareDir)
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"uboot.bin", "compatibility.json"} {
		data, err := os.ReadFile(filepath.Join(filepath.Dir(loader), name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, profile := range []string{"stock", "bopoha"} {
		var out, errout bytes.Buffer
		if err := buildWork(work, profile, &out); err != nil {
			t.Fatal(err)
		}
		stage := filepath.Join(work, profile)
		if runFlash([]string{"--stage", stage}, &out, &errout) != 0 {
			t.Fatal(errout.String())
		}
		if !strings.Contains(out.String(), "Plan only. No USB or board operation.") {
			t.Fatal("flash did not stop at the local plan")
		}
		if err := buildWork(work, profile, &out); err == nil {
			t.Fatal("overwrote a prepared stage")
		}
		settings := filepath.Join(stage, "settings.bin")
		if err := os.WriteFile(settings, []byte("changed"), 0600); err != nil {
			t.Fatal(err)
		}
		if runFlash([]string{"--stage", stage}, &out, &errout) == 0 {
			t.Fatal("accepted changed stage settings")
		}
	}
	raw, err := os.ReadFile(filepath.Join(vendor, "u-boot-bpi-m4.bin"))
	if err != nil {
		t.Fatal(err)
	}
	raw[0] ^= 1
	if _, err := packStockLoader(raw); err == nil {
		t.Fatal("accepted changed raw stock loader")
	}
}

func TestWorkflowRejectsInvalidCommandsBeforeDownloadsOrBoardAccess(t *testing.T) {
	for _, args := range [][]string{{"prepare"}, {"prepare", "--output", "unused", "--profile", "5.9"}, {"build", "--work", "unused", "--profile", "7.x"}, {"flash"}, {"flash", "--stage", "unused", "--write"}, {"flash", "--stage", "unused", "--device", "/dev/bus/usb/001/001"}} {
		var out, errout bytes.Buffer
		if Run(args, &out, &errout) == 0 {
			t.Fatalf("accepted %v", args)
		}
	}
	var out bytes.Buffer
	for _, cmd := range []string{"prepare", "build", "flash"} {
		if Run([]string{cmd, "--help"}, &out, &out) != 0 {
			t.Fatalf("help failed: %s", cmd)
		}
	}
}

func TestActualFirmwareRPMExtraction(t *testing.T) {
	rpm := os.Getenv("BPI_M4_PUBLIC_RPM")
	if rpm == "" {
		t.Skip("public RPM path is not set")
	}
	archive, err := exec.Command("rpm2cpio", rpm).Output()
	if err != nil {
		t.Fatal(err)
	}
	files, err := extractFirmwareCPIO(archive)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkInstallLoader(files[firmwareDir+"/uboot.bin"], files[firmwareDir+"/compatibility.json"]); err != nil {
		t.Fatal(err)
	}
}

func TestFirmwareExtractorResolvesRPMHardlinksInMemory(t *testing.T) {
	archive := firmwareArchive()
	firstName := "./usr/lib/bpi-m4/spi/1GB/header-key.bin"
	secondName := "./usr/lib/bpi-m4/spi/2GB/header-key.bin"
	data := bytes.Repeat([]byte{0x42}, 16)
	hardlink := func(name string, payload []byte) []byte {
		entry := cpioEntry(name, payload, 0100644)
		copy(entry[6:14], []byte("0000002a"))
		copy(entry[38:46], []byte("00000002"))
		return entry
	}
	archive = bytes.Replace(archive, cpioEntry(firstName, data, 0100644), hardlink(firstName, nil), 1)
	archive = bytes.Replace(archive, cpioEntry(secondName, data, 0100644), hardlink(secondName, data), 1)
	archive = append(archive, cpioEntry("TRAILER!!!", nil, 0)...)
	files, err := extractFirmwareCPIO(archive)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(files[strings.TrimPrefix(firstName, "./")], data) {
		t.Fatal("hardlink bytes were not resolved")
	}
}
