// SPDX-License-Identifier: BSD-3-Clause
package usb

import (
	"bytes"
	"crypto/aes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const publicHeaderKey = "68ad2bc68091ec6ada3c517fe5b7bdac"
const publicPrefixHash = "d68c0e5ad04cdacc027eb3238379f97ada58c56912050e4a22819b53e4cd37c5"
const publicDDRHash = "3318d415ec07d54c7e27a9f2d578ac83b2d5492e5c5705b8df42508a5b11a8fd"
const publicFSBLHash = "cd201712e767b8de74fe421b9fedde1fe3f31255115a174012fc7e3050716228"

func matchesHash(data []byte, hash string) bool {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) == hash
}

// Install accepts only the public 2 GiB boot components and an erased tail.
// Restore keeps its separate same-board preservation checks.
func prepareInstall(image, key, settings []byte, hash string) (preparedSPI, error) {
	if err := checkPublicInstall(image, key, hash); err != nil {
		return preparedSPI{}, err
	}
	if err := checkSettings(settings); err != nil {
		return preparedSPI{}, err
	}
	return preparedSPI{bytes.Clone(image), bytes.Clone(settings), hash}, nil
}

func checkPublicInstall(image, key []byte, hash string) error {
	if hex.EncodeToString(key) != publicHeaderKey {
		return errors.New("install requires the public BPI-M4 SPI header key")
	}
	if err := checkSPIImage(image, key, hash); err != nil {
		return err
	}
	records, err := spiRecords(image, key)
	if err != nil {
		return err
	}
	if !matchesHash(image[:spiHeader], publicPrefixHash) || !matchesHash(records[0], publicDDRHash) || !matchesHash(records[2], publicFSBLHash) {
		return errors.New("install requires the verified public 2 GiB ROM, parameters, DDR, and SPI FSBL")
	}
	if err := checkPublicLoader(records[1]); err != nil {
		return err
	}
	end := spiHeader + 96
	for _, r := range records {
		end += len(r)
	}
	for _, b := range image[end:] {
		if b != 0xff {
			return errors.New("install requires an erased unused and factory area; use restore for a saved board image")
		}
	}
	return nil
}

// The firmware RPM keeps compatibility.json next to its packed loader.
func checkInstallLoader(loader, metadata []byte) error {
	var m struct {
		Format string `json:"format"`
		RAM    int    `json:"ram_gib"`
		DDR    struct {
			Size int    `json:"bytes"`
			Hash string `json:"sha256"`
		} `json:"ddr"`
		FSBL struct {
			Size int    `json:"bytes"`
			Hash string `json:"sha256"`
		} `json:"fsbl"`
		Loader struct {
			Size int    `json:"bytes"`
			Hash string `json:"sha256"`
		} `json:"loader"`
	}
	dec := json.NewDecoder(bytes.NewReader(metadata))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return fmt.Errorf("loader compatibility: %w", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return errors.New("loader compatibility must contain one JSON object")
	}
	if m.Format != "bpi-m4-spi-loader-v1" || m.RAM != 2 || m.DDR.Size != 2952 || m.DDR.Hash != publicDDRHash || m.FSBL.Size != 31240 || m.FSBL.Hash != publicFSBLHash || m.Loader.Size != len(loader) || !matchesHash(loader, m.Loader.Hash) {
		return errors.New("loader compatibility does not match the public 2 GiB DDR, FSBL, or loader bytes")
	}
	return checkBOPOHALoader(loader)
}

func checkBOPOHALoader(loader []byte) error {
	if len(loader) < 4 || binary.LittleEndian.Uint32(loader)&0xfc000000 != 0x14000000 || !bytes.Contains(loader, []byte("BOPOHA/BPI-M4-SPI")) || !bytes.Contains(loader, []byte("BPI_M4_SPI_BOOT")) {
		return errors.New("install requires the packed BOPOHA SPI loader")
	}
	return checkBootSHA256(loader)
}

func checkPublicLoader(loader []byte) error {
	if matchesHash(loader, stockRecordHash) {
		return checkBootSHA256(loader)
	}
	return checkBOPOHALoader(loader)
}

type publicComponent struct {
	name string
	size int
	hash string
}

var installComponents = []publicComponent{
	{"bootmon-new.bin", 91896, "edda59e18466e8d23f879c42973c7f16b63cd80940acea655314e991e94757c5"},
	{"mips-bootmon-new.bin", 872, "cfac7a6cf9a33de310270dc05bb07d5b6ec6286c50d764c91681e7bff613e312"},
	{"bind.bin.hex", 4094304, "6929f6ebaf768455aacbf34142fb379412d1a7bf955a54b7d0e98e57c1d6093c"},
	{"fsbl-loader-spi-00.00-bootcode-addr-0x00100000.bin.enc", 31240, publicFSBLHash},
}

func readInstallComponents(dir string) ([][]byte, error) {
	var files [][]byte
	for _, c := range installComponents {
		data, err := readRegularFile(filepath.Join(dir, c.name), c.size)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.name, err)
		}
		if len(data) != c.size || !matchesHash(data, c.hash) {
			return nil, fmt.Errorf("%s: public vendor size or SHA256 failed", c.name)
		}
		files = append(files, data)
	}
	return files, nil
}

func extractPublicDDR(text, key []byte) ([]byte, error) {
	data, err := hex.DecodeString(strings.Join(strings.Fields(string(text)), ""))
	if err != nil || len(data) < spiHeader+96+2952 {
		return nil, errors.New("invalid public vendor hex image")
	}
	cipher, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	header := make([]byte, 96)
	for off := 0; off < len(header); off += aes.BlockSize {
		cipher.Decrypt(header[off:], data[spiHeader+off:])
	}
	sum := sha256.Sum256(header[:64])
	if !bytes.Equal(sum[:], header[64:]) || binary.LittleEndian.Uint32(header) != 2952-spiRecordTrailer {
		return nil, errors.New("public DDR header check failed")
	}
	ddr := data[spiHeader+96 : spiHeader+96+2952]
	if !matchesHash(ddr, publicDDRHash) {
		return nil, errors.New("public packed DDR SHA256 failed")
	}
	return ddr, nil
}

func assemblePublicInstall(arm, mips, ddr, boot, fsbl, key []byte) ([]byte, error) {
	if len(arm) > 188*1024 || len(mips) > 4*1024 {
		return nil, errors.New("public boot code exceeds its slot")
	}
	if err := checkBootSHA256(boot); err != nil {
		return nil, err
	}
	image := bytes.Repeat([]byte{0xff}, spiCapacity)
	clear(image[:spiHeader])
	copy(image, arm)
	copy(image[188*1024:], mips)
	header := make([]byte, 96)
	offset := spiHeader + 96
	for i, r := range [][]byte{ddr, boot, fsbl} {
		if len(r) <= spiRecordTrailer || len(r) > spiFactory-offset {
			return nil, errors.New("install boot records exceed the boot area")
		}
		binary.LittleEndian.PutUint32(header[i*4:], uint32(len(r)-spiRecordTrailer))
		copy(image[offset:], r)
		offset += len(r)
	}
	sum := sha256.Sum256(header[:64])
	copy(header[64:], sum[:])
	cipher, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	for off := 0; off < len(header); off += aes.BlockSize {
		cipher.Encrypt(image[spiHeader+off:], header[off:])
	}
	sum = sha256.Sum256(image)
	if err := checkPublicInstall(image, key, hex.EncodeToString(sum[:])); err != nil {
		return nil, err
	}
	return image, nil
}

const prepareInstallUsage = `Usage: bpi-m4-usb-recovery prepare-install --vendor-dir DIR --loader FILE
       --header-key FILE --output NEW_DIR --ram-gib 2
Build a 16 MiB SPI image from checked public vendor files and packed BOPOHA U-Boot.
The loader requires its matching compatibility.json in the same directory.
No board backup is required. Factory settings are erased in the new image.
Read local files only. No USB or board operation. Boot of this image needs a board test.
`

func runPrepareInstall(args []string, out, errout io.Writer) int {
	fs := flag.NewFlagSet("prepare-install", flag.ContinueOnError)
	fs.SetOutput(errout)
	fs.Usage = func() { fmt.Fprint(errout, prepareInstallUsage) }
	dir := fs.String("vendor-dir", "", "directory with original public vendor files")
	loader := fs.String("loader", "", "packed BOPOHA uboot.bin from the checked firmware RPM")
	keyPath := fs.String("header-key", "", "public 16-byte SPI header key")
	output := fs.String("output", "", "new output directory")
	ram := fs.Int("ram-gib", 0, "physical board RAM; only 2 GiB is supported")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}
	if fs.NArg() != 0 || *dir == "" || *loader == "" || *keyPath == "" || *output == "" || *ram != 2 {
		fs.Usage()
		return 1
	}
	fail := func(err error) int { fmt.Fprintln(errout, "bpi-m4-usb-recovery:", err); return 1 }
	files, err := readInstallComponents(*dir)
	if err != nil {
		return fail(err)
	}
	key, err := readRegularFile(*keyPath, 16)
	if err != nil {
		return fail(err)
	}
	if hex.EncodeToString(key) != publicHeaderKey {
		return fail(errors.New("incorrect public header key"))
	}
	boot, err := readRegularFile(*loader, spiFactory-spiHeader-96)
	if err != nil {
		return fail(err)
	}
	metadata, err := readRegularFile(filepath.Join(filepath.Dir(*loader), "compatibility.json"), 4096)
	if err != nil {
		return fail(err)
	}
	if err := checkInstallLoader(boot, metadata); err != nil {
		return fail(err)
	}
	ddr, err := extractPublicDDR(files[2], key)
	if err != nil {
		return fail(err)
	}
	image, err := assemblePublicInstall(files[0], files[1], ddr, boot, files[3], key)
	if err != nil {
		return fail(err)
	}
	if err := os.Mkdir(*output, 0700); err != nil {
		return fail(err)
	}
	sum := sha256.Sum256(image)
	hash := hex.EncodeToString(sum[:])
	if err := os.WriteFile(filepath.Join(*output, "TARGET.BIN"), image, 0600); err != nil {
		return fail(err)
	}
	if err := os.WriteFile(filepath.Join(*output, "SHA256SUMS"), []byte(hash+"  TARGET.BIN\n"), 0600); err != nil {
		return fail(err)
	}
	fmt.Fprintf(out, "Install image: %s\nSHA256: %s\n", filepath.Join(*output, "TARGET.BIN"), hash)
	fmt.Fprintln(out, "Public 2 GiB boot components checked. Factory area is erased. No board backup was used.")
	fmt.Fprintln(out, "Local files only. No USB or board operation. Boot of this image needs a board test.")
	return 0
}
