// SPDX-License-Identifier: LicenseRef-BOPOHA-NonCommercial
package usb

import (
	"bytes"
	"crypto/aes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"testing"
)

func testBootRecord(data []byte) []byte {
	b := append([]byte{}, data...)
	zeros := (56 - (len(data)+1)%64 + 64) % 64
	b = append(b, 0x80)
	b = append(b, make([]byte, zeros+8)...)
	binary.BigEndian.PutUint64(b[len(b)-8:], uint64(len(data))*8)
	hash := sha256.Sum256(data)
	return append(b, hash[:]...)
}

func testSPIImage(t *testing.T, boot []byte) ([]byte, []byte) {
	t.Helper()
	image, key := make([]byte, spiCapacity), make([]byte, 16)
	header := make([]byte, 96)
	sizes := []int{32, len(boot) - spiRecordTrailer, 32}
	if sizes[1] <= 0 {
		t.Fatal("test boot record is too small")
	}
	for i, n := range sizes {
		binary.LittleEndian.PutUint32(header[4*i:], uint32(n))
	}
	hash := sha256.Sum256(header[:64])
	copy(header[64:], hash[:])
	cipher, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	for off := 0; off < len(header); off += aes.BlockSize {
		cipher.Encrypt(image[spiHeader+off:], header[off:])
	}
	copy(image[spiHeader+96+sizes[0]+spiRecordTrailer:], boot)
	return image, key
}

func imageHash(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func TestSPIImageRequiresTrustedHashAndPackedBootloader(t *testing.T) {
	boot := testBootRecord(bytes.Repeat([]byte{0x42}, 640))
	image, key := testSPIImage(t, boot)
	if err := checkSPIImage(image, key, imageHash(image)); err != nil {
		t.Fatal(err)
	}
	if err := checkSPIImage(image, key, imageHash(make([]byte, spiCapacity))); err == nil {
		t.Fatal("accepted the wrong whole-image hash")
	}
	image[spiHeader] ^= 1
	if err := checkSPIImage(image, key, imageHash(image)); err == nil {
		t.Fatal("accepted a damaged SPI header")
	}
	image, key = testSPIImage(t, bytes.Repeat([]byte{0x42}, 640))
	if err := checkSPIImage(image, key, imageHash(image)); err == nil {
		t.Fatal("accepted a raw bootloader without its SHA256 record")
	}
}

func TestBootDigestDetectsPayloadDamage(t *testing.T) {
	boot := testBootRecord(bytes.Repeat([]byte{0x42}, 640))
	boot[0] ^= 1
	if err := checkBootSHA256(boot); err == nil {
		t.Fatal("accepted bootloader data that did not match the digest")
	}
}
