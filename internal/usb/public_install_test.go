// SPDX-License-Identifier: BSD-3-Clause
package usb

import (
	"bytes"
	"crypto/aes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// Public integration files are optional. CI runs without external downloads.
func publicFixture(t *testing.T) ([]byte, []byte) {
	t.Helper()
	dir := os.Getenv("BPI_M4_PUBLIC_VENDOR_DIR")
	loader := os.Getenv("BPI_M4_PUBLIC_LOADER")
	if dir == "" || loader == "" {
		t.Skip("public fixture paths are not set")
	}
	files, err := readInstallComponents(dir)
	if err != nil {
		t.Fatal(err)
	}
	key, err := hex.DecodeString(publicHeaderKey)
	if err != nil {
		t.Fatal(err)
	}
	ddr, err := extractPublicDDR(files[2], key)
	if err != nil {
		t.Fatal(err)
	}
	boot, err := os.ReadFile(loader)
	if err != nil {
		t.Fatal(err)
	}
	image, err := assemblePublicInstall(files[0], files[1], ddr, boot, files[3], key)
	if err != nil {
		t.Fatal(err)
	}
	return image, key
}

func TestPublicInstallRejectsChangedBootAndFactoryData(t *testing.T) {
	image, key := publicFixture(t)
	if err := checkPublicInstall(image, key, imageHash(image)); err != nil {
		t.Fatal(err)
	}
	records, err := spiRecords(image, key)
	if err != nil {
		t.Fatal(err)
	}
	fsbl := spiHeader + 96 + len(records[0]) + len(records[1])
	end := fsbl + len(records[2])
	for _, off := range []int{0, 188 * 1024, 0x30000, spiHeader + 96, fsbl, end, spiFactory, spiCapacity - 1} {
		changed := bytes.Clone(image)
		changed[off] ^= 1
		// A new whole-image hash must not bypass component or factory checks.
		if err := checkPublicInstall(changed, key, imageHash(changed)); err == nil {
			t.Fatalf("accepted changed public image at 0x%x", off)
		}
	}
	changed := bytes.Clone(image)
	changed[spiHeader+96+len(records[0])] ^= 1
	if err := checkPublicInstall(changed, key, imageHash(changed)); err == nil {
		t.Fatal("accepted a damaged loader")
	}
	wrongKey := bytes.Clone(key)
	wrongKey[0] ^= 1
	if err := checkPublicInstall(image, wrongKey, imageHash(image)); err == nil {
		t.Fatal("accepted a different key")
	}
}

func TestInstallCannotUseRestoreAsAFactoryBypass(t *testing.T) {
	image, key := publicFixture(t)
	changed := bytes.Clone(image)
	changed[spiFactory] = 0x42
	if err := checkPreservedSPI(image, changed, key); err == nil {
		t.Fatal("restore preservation check accepted erased factory data")
	}
	stage := filepath.Join(t.TempDir(), "stage")
	args := []string{"--vendor-dir", os.Getenv("BPI_M4_PUBLIC_VENDOR_DIR"), "--loader", os.Getenv("BPI_M4_PUBLIC_LOADER"), "--header-key", filepath.Join(t.TempDir(), "key"), "--output", stage, "--ram-gib", "2"}
	if err := os.WriteFile(args[5], key, 0600); err != nil {
		t.Fatal(err)
	}
	var out, errout bytes.Buffer
	if runPrepareInstall(args, &out, &errout) != 0 {
		t.Fatal(errout.String())
	}
	built, err := os.ReadFile(filepath.Join(stage, "TARGET.BIN"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(image, built) {
		t.Fatal("CLI output differs from the checked image")
	}
	if runPrepareInstall(args, &out, &errout) == 0 {
		t.Fatal("overwrote an existing output directory")
	}
}

func TestPublicInstallRejectsGenericValidImage(t *testing.T) {
	image, key := testSPIImage(t, testBootRecord(bytes.Repeat([]byte{0x42}, 640)))
	// Use the public key and a valid header, so the source check must reject it.
	old, _ := aes.NewCipher(key)
	header := make([]byte, 96)
	for off := 0; off < 96; off += 16 {
		old.Decrypt(header[off:], image[spiHeader+off:])
	}
	key, _ = hex.DecodeString(publicHeaderKey)
	cipher, _ := aes.NewCipher(key)
	for off := 0; off < 96; off += 16 {
		cipher.Encrypt(image[spiHeader+off:], header[off:])
	}
	if err := checkSPIImage(image, key, imageHash(image)); err != nil {
		t.Fatal(err)
	}
	if err := checkPublicInstall(image, key, imageHash(image)); err == nil {
		t.Fatal("accepted arbitrary boot components")
	}
}

func TestPublicDDRRejectsAChangedHeader(t *testing.T) {
	image, key := publicFixture(t)
	header := make([]byte, 96)
	cipher, _ := aes.NewCipher(key)
	for off := 0; off < 96; off += 16 {
		cipher.Decrypt(header[off:], image[spiHeader+off:])
	}
	binary.LittleEndian.PutUint32(header, 1)
	sum := sha256.Sum256(header[:64])
	copy(header[64:], sum[:])
	for off := 0; off < 96; off += 16 {
		cipher.Encrypt(image[spiHeader+off:], header[off:])
	}
	text := []byte(hex.EncodeToString(image[:spiHeader+96+2952]))
	if _, err := extractPublicDDR(text, key); err == nil {
		t.Fatal("accepted a changed DDR record length")
	}
}

func TestPublicLoaderRequiresMatchingRAMAndDigest(t *testing.T) {
	loader := os.Getenv("BPI_M4_PUBLIC_LOADER")
	if loader == "" {
		t.Skip("public loader path is not set")
	}
	boot, err := os.ReadFile(loader)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := os.ReadFile(filepath.Join(filepath.Dir(loader), "compatibility.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := checkInstallLoader(boot, meta); err != nil {
		t.Fatal(err)
	}
	wrongRAM := bytes.Replace(meta, []byte("\"ram_gib\": 2"), []byte("\"ram_gib\": 1"), 1)
	if bytes.Equal(meta, wrongRAM) {
		t.Fatal("test did not change RAM")
	}
	if err := checkInstallLoader(boot, wrongRAM); err == nil {
		t.Fatal("accepted 1 GiB metadata")
	}
	boot = bytes.Clone(boot)
	boot[100] ^= 1
	if err := checkInstallLoader(boot, meta); err == nil {
		t.Fatal("accepted a loader with a different digest")
	}
}
