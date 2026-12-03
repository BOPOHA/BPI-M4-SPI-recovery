// SPDX-License-Identifier: BSD-3-Clause
package usb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const stockRawHash = "7bb1a0310090aac90dcac9a6e792120639039fbdebd4a4789a9770c63df60915"
const stockRecordHash = "c00836c7a5f0752b32706f99e07b18715bec42fae66661ac3fefd8250b1930be"
const upstreamRoot = "https://raw.githubusercontent.com/BPI-SINOVOIP/BPI-M4-bsp/25f5b88ec4ba34029f964693dc34028b26e6c67c/"
const firmwareDir = "usr/lib/bpi-m4/spi/2GB"

func packStockLoader(raw []byte) ([]byte, error) {
	if len(raw) != 551808 || !matchesHash(raw, stockRawHash) {
		return nil, errors.New("stock loader size or SHA256 failed")
	}
	boot := bytes.Clone(raw)
	zeros := (56 - (len(raw)+1)%64 + 64) % 64
	boot = append(boot, 0x80)
	boot = append(boot, make([]byte, zeros+8)...)
	binary.BigEndian.PutUint64(boot[len(boot)-8:], uint64(len(raw))*8)
	sum := sha256.Sum256(raw)
	boot = append(boot, sum[:]...)
	if !matchesHash(boot, stockRecordHash) {
		return nil, errors.New("stock loader record SHA256 failed")
	}
	return boot, checkBootSHA256(boot)
}

func validProfile(profile string) bool { return profile == "stock" || profile == "bopoha" }

func writeInstallStage(dir string, image, key, settings []byte, profile string) error {
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	manifest := ""
	for _, file := range []struct {
		name string
		data []byte
	}{{"TARGET.BIN", image}, {"header-key.bin", key}, {"settings.bin", settings}, {"PROFILE", []byte(profile + "\n")}} {
		if err := os.WriteFile(filepath.Join(dir, file.name), file.data, 0600); err != nil {
			return err
		}
		sum := sha256.Sum256(file.data)
		manifest += fmt.Sprintf("%x  %s\n", sum, file.name)
	}
	return os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(manifest), 0600)
}

func buildWork(work, profile string, out io.Writer) error {
	if !validProfile(profile) {
		return errors.New("profile must be stock or bopoha")
	}
	vendor := filepath.Join(work, "vendor")
	files, err := readInstallComponents(vendor)
	if err != nil {
		return err
	}
	key, _ := hex.DecodeString(publicHeaderKey)
	settings, err := readRegularFile(filepath.Join(vendor, "hw_setting_2DDR4_2GB_2400.bin"), settingsSize)
	if err != nil {
		return err
	}
	if err := checkSettings(settings); err != nil {
		return err
	}
	var boot []byte
	if profile == "stock" {
		raw, err := readRegularFile(filepath.Join(vendor, "u-boot-bpi-m4.bin"), 551808)
		if err != nil {
			return err
		}
		boot, err = packStockLoader(raw)
		if err != nil {
			return err
		}
	} else {
		root := filepath.Join(work, "root", firmwareDir)
		boot, err = readRegularFile(filepath.Join(root, "uboot.bin"), spiFactory-spiHeader-96)
		if err != nil {
			return err
		}
		metadata, err := readRegularFile(filepath.Join(root, "compatibility.json"), 4096)
		if err != nil {
			return err
		}
		if err := checkInstallLoader(boot, metadata); err != nil {
			return err
		}
	}
	ddr, err := extractPublicDDR(files[2], key)
	if err != nil {
		return err
	}
	image, err := assemblePublicInstall(files[0], files[1], ddr, boot, files[3], key)
	if err != nil {
		return err
	}
	stage := filepath.Join(work, profile)
	if err := writeInstallStage(stage, image, key, settings, profile); err != nil {
		return err
	}
	fmt.Fprintf(out, "Built %s SPI image: %s\n", profile, filepath.Join(stage, "TARGET.BIN"))
	fmt.Fprintln(out, "Factory settings are erased in this image. No board backup was used.")
	fmt.Fprintln(out, "No USB or board operation. This public-file image needs a board boot test.")
	fmt.Fprintf(out, "Check: bpi-m4-usb-recovery flash --stage %q\n", stage)
	return nil
}

func downloadVendor(client *http.Client, url, path string, c publicComponent) error {
	response, err := client.Get(url)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("vendor download HTTP status %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, int64(c.size)+1))
	if err != nil {
		return err
	}
	if len(data) != c.size || !matchesHash(data, c.hash) {
		return fmt.Errorf("%s: downloaded size or SHA256 failed", c.name)
	}
	return os.WriteFile(path, data, 0600)
}

func downloadInputs(work string, out io.Writer) error {
	client := &http.Client{Timeout: 2 * time.Minute}
	base := upstreamRoot + "u-boot-rtk/examples/flash_writer_vm/"
	for _, c := range append(append([]publicComponent{}, installComponents...), publicComponent{"u-boot-bpi-m4.bin", 551808, stockRawHash}, publicComponent{"hw_setting_2DDR4_2GB_2400.bin", settingsSize, settingsHash}) {
		url := base + "bootimage/rtd1395/0001/" + c.name
		switch c.name {
		case "bind.bin.hex":
			url = base + "Bind/bind.bin.hex"
		case "u-boot-bpi-m4.bin":
			url = upstreamRoot + "rtk-pack/rtk/bpi-m4/configs/default/linux/u-boot-bpi-m4.bin"
		case "hw_setting_2DDR4_2GB_2400.bin":
			url = "https://raw.githubusercontent.com/BOPOHA/BPI-M4-binaries/6b0a06034712882ef07b4d4d40c75751b08f5f30/vendor/bpi-m4/" + c.name
		}
		fmt.Fprintf(out, "Download and check %s\n", c.name)
		if err := downloadVendor(client, url, filepath.Join(work, "vendor", c.name), c); err != nil {
			return err
		}
	}
	return nil
}

func hostCommand(out io.Writer, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s failed: %w", name, err)
	}
	return nil
}

func firmwarePaths() map[string]int {
	prefix := "usr/lib/bpi-m4/spi/"
	paths := map[string]int{prefix + "SHA256SUMS": 16384, prefix + "SPICRC.BIN": 65536, prefix + "handoff-template.bin": 65536}
	for _, ram := range []string{"1GB/", "2GB/"} {
		for name, limit := range map[string]int{"uboot.bin": spiFactory - spiHeader - 96, "header-key.bin": 16, "compatibility.json": 4096, "build-info": 4096, "uboot.config": 256 * 1024} {
			paths[prefix+ram+name] = limit
		}
	}
	return paths
}

// Extract only selected regular files. Never run RPM scripts or trust archive paths.
func extractFirmwareCPIO(archive []byte) (map[string][]byte, error) {
	wanted := firmwarePaths()
	files := map[string][]byte{}
	hardlinkNames := map[string][]string{}
	hardlinkData := map[string][]byte{}
	offset := 0
	for {
		if offset+110 > len(archive) {
			return nil, errors.New("truncated RPM CPIO header")
		}
		header := archive[offset : offset+110]
		if string(header[:6]) != "070701" {
			return nil, errors.New("RPM payload must use newc CPIO")
		}
		number := func(start int) (int, error) {
			n, e := strconv.ParseUint(string(header[start:start+8]), 16, 32)
			return int(n), e
		}
		inode, e0 := number(6)
		mode, e1 := number(14)
		links, e4 := number(38)
		devMajor, e5 := number(62)
		devMinor, e6 := number(70)
		size, e2 := number(54)
		namesize, e3 := number(94)
		if e0 != nil || e1 != nil || e2 != nil || e3 != nil || e4 != nil || e5 != nil || e6 != nil || namesize < 1 || namesize > 4096 {
			return nil, errors.New("invalid RPM CPIO fields")
		}
		offset += 110
		if namesize > len(archive)-offset || archive[offset+namesize-1] != 0 {
			return nil, errors.New("invalid RPM CPIO name")
		}
		name := strings.TrimPrefix(string(archive[offset:offset+namesize-1]), "./")
		offset = (offset + namesize + 3) &^ 3
		if size > len(archive)-offset || offset > len(archive) {
			return nil, errors.New("truncated RPM CPIO data")
		}
		if name == "TRAILER!!!" {
			break
		}
		if limit, ok := wanted[name]; ok {
			_, duplicate := files[name]
			if mode&0170000 != 0100000 || size > limit || duplicate || (size == 0 && links < 2) {
				return nil, fmt.Errorf("invalid or duplicate firmware file: %s", name)
			}
			files[name] = bytes.Clone(archive[offset : offset+size])
			if links > 1 {
				group := fmt.Sprintf("%d:%d:%d", devMajor, devMinor, inode)
				hardlinkNames[group] = append(hardlinkNames[group], name)
				if size > 0 {
					if existing := hardlinkData[group]; existing != nil && !bytes.Equal(existing, files[name]) {
						return nil, errors.New("conflicting RPM hardlink data")
					}
					hardlinkData[group] = files[name]
				}
			}
		}
		offset = (offset + size + 3) &^ 3
	}
	// RPM can store identical header keys as hardlinks. Resolve bytes in memory.
	// Never create filesystem links from the archive.
	for group, names := range hardlinkNames {
		data := hardlinkData[group]
		for _, name := range names {
			if len(data) == 0 || len(data) > wanted[name] {
				return nil, errors.New("missing or oversized RPM hardlink data")
			}
			files[name] = bytes.Clone(data)
		}
	}
	if len(files) != len(wanted) {
		return nil, errors.New("RPM lacks required firmware files")
	}
	sums := map[string]string{}
	for _, line := range strings.Split(string(files["usr/lib/bpi-m4/spi/SHA256SUMS"]), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "./")
		if _, exists := sums[name]; exists {
			return nil, errors.New("duplicate firmware checksum")
		}
		sums[name] = fields[0]
	}
	for name, data := range files {
		if name == "usr/lib/bpi-m4/spi/SHA256SUMS" {
			continue
		}
		if !matchesHash(data, sums[name]) {
			return nil, fmt.Errorf("firmware SHA256 failed: %s", name)
		}
	}
	return files, nil
}

func downloadFirmware(work string, out io.Writer) error {
	rpms := filepath.Join(work, "rpms")
	fmt.Fprintln(out, "Download the latest published BOPOHA SPI RPM through DNF.")
	if err := hostCommand(out, "dnf", "--releasever=45", "--forcearch=aarch64", "--refresh", "--repo=copr:copr.fedorainfracloud.org:vorona:bpi-m4", "download", "--arch=aarch64", "--destdir", rpms, "bpi-m4-spi"); err != nil {
		return err
	}
	paths, err := filepath.Glob(filepath.Join(rpms, "bpi-m4-spi-*.aarch64.rpm"))
	if err != nil || len(paths) != 1 {
		return errors.New("need exactly one downloaded SPI firmware RPM")
	}
	var signature bytes.Buffer
	if err := hostCommand(io.MultiWriter(out, &signature), "rpmkeys", "--checksig", paths[0]); err != nil {
		return err
	}
	if !strings.Contains(signature.String(), "signatures OK") {
		return errors.New("RPM signature verification did not report signatures OK")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "rpm2cpio", paths[0])
	var archive bytes.Buffer
	// A signed SPI firmware RPM is small. Stop extraction if its payload is too large.
	cmd.Stdout = &boundedOutput{buffer: &archive, limit: 32 * 1024 * 1024}
	cmd.Stderr = out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("rpm2cpio failed: %w", err)
	}
	files, err := extractFirmwareCPIO(archive.Bytes())
	if err != nil {
		return err
	}
	for name, data := range files {
		path := filepath.Join(work, "root", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			return err
		}
	}
	fmt.Fprintln(out, "RPM signature and extracted firmware SHA256 checks passed.")
	return nil
}

type boundedOutput struct {
	buffer *bytes.Buffer
	limit  int
}

func (w *boundedOutput) Write(data []byte) (int, error) {
	if len(data) > w.limit-w.buffer.Len() {
		return 0, errors.New("RPM payload exceeds 32 MiB")
	}
	return w.buffer.Write(data)
}

const prepareUsage = `Usage: bpi-m4-usb-recovery prepare --output NEW_DIR [--profile bopoha|stock]
Download and check public vendor files. For bopoha, get the latest SPI RPM through DNF.
Build a complete 2 GiB DDR4 SPI image. Default profile: bopoha.
No USB or board operation. Factory settings are erased in the new image.
The public-file image still needs a board boot test.
`
const buildUsage = `Usage: bpi-m4-usb-recovery build --work DIR [--profile bopoha|stock]
Build from previously checked local inputs. Default profile: bopoha.
No download, USB, or board operation. Each profile needs a new stage directory.
stock uses vendor U-Boot for the original two-stage SD boot path.
bopoha uses BOPOHA U-Boot for its SD boot path. Neither profile installs Linux.
`

func runWorkflowBuild(args []string, out, errout io.Writer, download bool) int {
	name, usage := "build", buildUsage
	if download {
		name, usage = "prepare", prepareUsage
	}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(errout)
	fs.Usage = func() { fmt.Fprint(errout, usage) }
	pathFlag := "work"
	if download {
		pathFlag = "output"
	}
	work := fs.String(pathFlag, "", "work directory")
	profile := fs.String("profile", "bopoha", "SPI loader profile: bopoha or stock")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}
	if fs.NArg() != 0 || *work == "" || !validProfile(*profile) {
		fs.Usage()
		return 1
	}
	fail := func(err error) int { fmt.Fprintln(errout, "bpi-m4-usb-recovery:", err); return 1 }
	path, err := filepath.Abs(*work)
	if err != nil {
		return fail(err)
	}
	if download {
		if *profile == "bopoha" {
			for _, cmd := range []string{"dnf", "rpmkeys", "rpm2cpio"} {
				if _, err := exec.LookPath(cmd); err != nil {
					return fail(err)
				}
			}
		}
		if err := os.Mkdir(path, 0700); err != nil {
			return fail(err)
		}
		for _, dir := range []string{"vendor", "rpms", "root"} {
			if err := os.Mkdir(filepath.Join(path, dir), 0700); err != nil {
				return fail(err)
			}
		}
		fmt.Fprintln(out, "Host downloads and local files only. No USB or board operation.")
		if err := downloadInputs(path, out); err != nil {
			return fail(err)
		}
		if *profile == "bopoha" {
			if err := downloadFirmware(path, out); err != nil {
				return fail(err)
			}
		}
	}
	if err := buildWork(path, *profile, out); err != nil {
		return fail(err)
	}
	return 0
}

const flashUsage = `Usage: bpi-m4-usb-recovery flash --stage DIR [--write --key-rescue --device /dev/bus/usb/BBB/DDD]
Check a complete public-file stage from prepare or build. No backup is required.
Without --write: local checks only. With --write: set up RAM and program all SPI.
Factory settings will be erased. UART is not required.
--key-rescue confirms SW2 at 0 and the rescue key held during power-on.
USB detection alone does not prove SPI selection.
`

func runFlash(args []string, out, errout io.Writer) int {
	fs := flag.NewFlagSet("flash", flag.ContinueOnError)
	fs.SetOutput(errout)
	fs.Usage = func() { fmt.Fprint(errout, flashUsage) }
	stage := fs.String("stage", "", "stage from prepare or build")
	write := fs.Bool("write", false, "erase and program the complete SPI chip")
	keyRescue := fs.Bool("key-rescue", false, "confirm entry with SW2 at 0 and the rescue key held during power-on")
	device := fs.String("device", "", "current Realtek USB rescue device path")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}
	if fs.NArg() != 0 || *stage == "" || *write && *device == "" || !*write && *device != "" {
		fs.Usage()
		return 1
	}
	fail := func(err error) int { fmt.Fprintln(errout, "bpi-m4-usb-recovery:", err); return 1 }
	if *write && !*keyRescue {
		return fail(errors.New("--write requires --key-rescue; enter rescue with SW2 at 0 and the key held during power-on"))
	}
	manifest, err := readRegularFile(filepath.Join(*stage, "SHA256SUMS"), 4096)
	if err != nil {
		return fail(err)
	}
	files := map[string]int{"TARGET.BIN": spiCapacity, "header-key.bin": 16, "settings.bin": settingsSize, "PROFILE": 32}
	checked := map[string][]byte{}
	imageHash := ""
	for _, line := range strings.Split(string(manifest), "\n") {
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return fail(errors.New("invalid stage checksum line"))
		}
		limit, ok := files[fields[1]]
		if !ok || checked[fields[1]] != nil {
			return fail(errors.New("unknown or duplicate stage file"))
		}
		data, err := readRegularFile(filepath.Join(*stage, fields[1]), limit)
		if err != nil {
			return fail(err)
		}
		if !matchesHash(data, fields[0]) {
			return fail(fmt.Errorf("stage SHA256 failed: %s", fields[1]))
		}
		checked[fields[1]] = data
		if fields[1] == "TARGET.BIN" {
			imageHash = fields[0]
		}
	}
	if len(checked) != len(files) {
		return fail(errors.New("stage checksum record is incomplete"))
	}
	profile := strings.TrimSpace(string(checked["PROFILE"]))
	if !validProfile(profile) {
		return fail(errors.New("unsupported stage profile"))
	}
	p, err := prepareInstall(checked["TARGET.BIN"], checked["header-key.bin"], checked["settings.bin"], imageHash)
	if err != nil {
		return fail(err)
	}
	records, err := spiRecords(p.image, checked["header-key.bin"])
	if err != nil {
		return fail(err)
	}
	if (profile == "stock") != matchesHash(records[1], stockRecordHash) {
		return fail(errors.New("stage profile does not match the loader"))
	}
	fmt.Fprintf(out, "Checked %s stage. Image SHA256: %s\n", profile, imageHash)
	// runSPIProgram reads and checks the files again before any board access.
	command := []string{"--image", filepath.Join(*stage, "TARGET.BIN"), "--sha256", imageHash, "--header-key", filepath.Join(*stage, "header-key.bin"), "--settings", filepath.Join(*stage, "settings.bin"), "--ram-gib", "2"}
	if *write {
		command = append(command, "--write", "--key-rescue", "--device", *device)
	}
	return runSPIProgram(command, out, errout, true)
}
