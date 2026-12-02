// SPDX-License-Identifier: BSD-3-Clause
package usb

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// COPR checks the installed executable after RPM stripping. These commands
// use synthetic files only and must stop before any USB access.
func TestPackagedCLI(t *testing.T) {
	tool := os.Getenv("RECOVERY_TOOL")
	if tool == "" {
		t.Skip("set RECOVERY_TOOL to check the packaged executable")
	}
	for _, flag := range []string{"--version", "--help"} {
		out, err := exec.Command(tool, flag).CombinedOutput()
		if err != nil || !bytes.Contains(out, []byte("bpi-m4-usb-recovery")) {
			t.Fatalf("packaged %s: %v: %s", flag, err, out)
		}
	}
	for _, command := range []string{"prepare", "build", "flash"} {
		out, err := exec.Command(tool, command, "--help").CombinedOutput()
		if err != nil || !bytes.Contains(out, []byte("Usage: bpi-m4-usb-recovery "+command)) {
			t.Fatalf("packaged %s help: %v: %s", command, err, out)
		}
	}
	dir := t.TempDir()
	keyPath, imagePath, settingsPath := filepath.Join(dir, "key"), filepath.Join(dir, "image"), filepath.Join(dir, "settings")
	image, key := testSPIImage(t, testBootRecord(bytes.Repeat([]byte{0x42}, 640)))
	for name, data := range map[string][]byte{keyPath: key, imagePath: image, settingsPath: make([]byte, settingsSize)} {
		if err := os.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	out, err := exec.Command(tool, "image-check", "--image", imagePath, "--header-key", keyPath, "--sha256", imageHash(image)).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "Image check performed no board operation.") {
		t.Fatalf("packaged image check: %v: %s", err, out)
	}
	rawImage, _ := testSPIImage(t, bytes.Repeat([]byte{0x42}, 640))
	if err := os.WriteFile(imagePath, rawImage, 0600); err != nil {
		t.Fatal(err)
	}
	out, err = exec.Command(tool, "image-check", "--image", imagePath, "--header-key", keyPath, "--sha256", imageHash(rawImage)).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "U-Boot SHA256") {
		t.Fatalf("packaged raw-loader rejection: %v: %s", err, out)
	}
	if err := os.WriteFile(imagePath, image, 0600); err != nil {
		t.Fatal(err)
	}
	out, err = exec.Command(tool, "restore", "--image", imagePath, "--sha256", imageHash(image), "--backup", imagePath, "--backup-sha256", imageHash(image), "--header-key", keyPath, "--settings", settingsPath, "--ram-gib", "2").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "original hw_setting_2DDR4_2GB_2400.bin") {
		t.Fatalf("packaged invalid-DDR rejection: %v: %s", err, out)
	}
}
