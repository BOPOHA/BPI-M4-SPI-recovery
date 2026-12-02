// SPDX-License-Identifier: LicenseRef-BOPOHA-NonCommercial
package usb

import (
	"bytes"
	"crypto/aes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"syscall"
)

const spiCapacity = 16 * 1024 * 1024
const spiHeader = 0x30800
const spiFactory = 0x200000
const spiRecordTrailer = 520

func readRegularFile(path string, maxBytes int) ([]byte, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > int64(maxBytes) {
		return nil, errors.New("input must be a nonempty bounded regular file")
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(maxBytes)+1))
	if err != nil || len(b) != int(st.Size()) {
		return nil, errors.New("input size changed or the read failed")
	}
	return b, nil
}

// Check only the complete image hash, encrypted header, bounds, and U-Boot
// SHA256 record. This check does not validate DDR hardware or access a board.
func checkSPIImage(image, key []byte, expectedHash string) error {
	if len(image) != spiCapacity || len(key) != 16 {
		return errors.New("need a 16 MiB SPI image and a 16-byte header key")
	}
	want, err := hex.DecodeString(expectedHash)
	got := sha256.Sum256(image)
	if err != nil || len(want) != sha256.Size || !bytes.Equal(want, got[:]) {
		return errors.New("SPI image SHA256 does not match the trusted hash")
	}
	cipher, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	header := make([]byte, 96)
	for off := 0; off < len(header); off += aes.BlockSize {
		cipher.Decrypt(header[off:], image[spiHeader+off:])
	}
	hash := sha256.Sum256(header[:64])
	if !bytes.Equal(hash[:], header[64:]) {
		return errors.New("SPI header SHA256 failed")
	}
	if !bytes.Equal(header[12:64], make([]byte, 52)) {
		return errors.New("unsupported SPI header fields")
	}
	offset := spiHeader + len(header)
	var boot []byte
	for record := 0; record < 3; record++ {
		declared := uint64(binary.LittleEndian.Uint32(header[4*record:]))
		total := declared + spiRecordTrailer
		if declared == 0 || total > uint64(spiFactory-offset) {
			return errors.New("SPI boot records overlap factory data")
		}
		if record == 1 {
			boot = image[offset : offset+int(total)]
		}
		offset += int(total)
	}
	return checkBootSHA256(boot)
}

func checkBootSHA256(boot []byte) error {
	if len(boot) < 41 {
		return errors.New("U-Boot SHA256 record is too short")
	}
	bits := binary.BigEndian.Uint64(boot[len(boot)-40:])
	length := bits / 8
	if bits%8 != 0 || length == 0 || length >= uint64(len(boot)-40) {
		return errors.New("U-Boot SHA256 padding length is invalid")
	}
	n := int(length)
	zeros := (56 - (n+1)%64 + 64) % 64
	padding := make([]byte, 1+zeros+8)
	padding[0] = 0x80
	binary.BigEndian.PutUint64(padding[len(padding)-8:], bits)
	if !bytes.Equal(boot[n:len(boot)-32], padding) {
		return errors.New("U-Boot SHA256 padding is invalid")
	}
	hash := sha256.Sum256(boot[:n])
	if !bytes.Equal(hash[:], boot[len(boot)-32:]) {
		return errors.New("U-Boot SHA256 digest failed")
	}
	return nil
}

func runImageCheck(args []string, out, errout io.Writer) int {
	fs := flag.NewFlagSet("image-check", flag.ContinueOnError)
	fs.SetOutput(errout)
	imagePath := fs.String("image", "", "complete SPI image file")
	keyPath := fs.String("header-key", "", "16-byte SPI header key file")
	hash := fs.String("sha256", "", "trusted SHA256 of the complete SPI image")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}
	if fs.NArg() != 0 || *imagePath == "" || *keyPath == "" || *hash == "" {
		fmt.Fprintln(errout, "Usage: bpi-m4-usb-recovery image-check --image FILE --header-key FILE --sha256 HASH")
		return 1
	}
	image, err := readRegularFile(*imagePath, spiCapacity)
	if err == nil {
		var key []byte
		key, err = readRegularFile(*keyPath, 16)
		if err == nil {
			err = checkSPIImage(image, key, *hash)
		}
	}
	if err != nil {
		fmt.Fprintln(errout, "bpi-m4-usb-recovery:", err)
		return 1
	}
	fmt.Fprintln(out, "Complete SPI image SHA256 passed.")
	fmt.Fprintln(out, "SPI header and U-Boot SHA256 padding and digest passed.")
	fmt.Fprintln(out, "Image check performed no board operation.")
	return 0
}
