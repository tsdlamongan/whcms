package cli

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type githubRelease struct {
	TagName string         `json:"tag_name"`
	Assets  []releaseAsset `json:"assets"`
}

type releaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

// binaries are the files of a release archive; anything else in it is ignored.
var binaries = []string{"whcms", "whcms-api", "whcms-worker"}

var githubAPI = "https://api.github.com/repos/tsdlamongan/whcms/releases"

func cmdUpdate(args []string) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	version := fs.String("version", "", "version to install instead of the latest")
	checkOnly := fs.Bool("check", false, "only report whether an update is available")
	if err := fs.Parse(args); err != nil {
		return err
	}

	release, err := fetchRelease(*version)
	if err != nil {
		return err
	}
	current, target := strings.TrimPrefix(Version, "v"), strings.TrimPrefix(release.TagName, "v")
	if target == current {
		fmt.Printf("Already on %s\n", current)
		return nil
	}
	if *checkOnly {
		fmt.Printf("Update available: %s -> %s. Run 'whcms update' to install it.\n", current, target)
		return nil
	}

	installDir := getInstallDir()
	if _, err := requireInstall(installDir); err != nil {
		return err
	}
	binDir := filepath.Join(installDir, "bin")
	if err := downloadRelease(release, binDir); err != nil {
		return err
	}

	backupPath, err := defaultBackupPath(installDir)
	if err != nil {
		return err
	}
	fmt.Printf("Stopping WHCMS and backing up the database to %s\n", backupPath)
	if err := stopServices(); err != nil {
		return errors.Join(err, startServices(installDir))
	}
	if err := writeBackup(installDir, backupPath, false); err != nil {
		return errors.Join(fmt.Errorf("backup failed, nothing was updated: %w", err), startServices(installDir))
	}

	fmt.Printf("Installing %s\n", target)
	if err := swapBinaries(binDir); err != nil {
		return errors.Join(err, startServices(installDir))
	}
	if err := startServices(installDir); err != nil {
		return rollBack(installDir, backupPath, err)
	}
	fmt.Printf("Updated to %s\n", target)
	return nil
}

// rollBack puts the previous binaries back. It leaves the database alone: the
// new version may have accepted payments before it failed.
func rollBack(installDir, backupPath string, cause error) error {
	if err := restoreBinaries(filepath.Join(installDir, "bin")); err != nil {
		return errors.Join(fmt.Errorf("update failed: %w", cause), fmt.Errorf("rollback failed: %w", err))
	}
	if err := startServices(installDir); err != nil {
		return errors.Join(
			fmt.Errorf("update failed: %w", cause),
			fmt.Errorf("the previous version does not start either, probably because the database was already migrated; "+
				"to go back to the state before the update run 'whcms restore --input %s': %w", backupPath, err))
	}
	return fmt.Errorf("update failed, the previous version is running again: %w", cause)
}

// fetchRelease returns the given release, or the latest one for "".
func fetchRelease(version string) (*githubRelease, error) {
	path := "/latest"
	if version != "" {
		path = "/tags/v" + strings.TrimPrefix(version, "v")
	}
	client := http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(githubAPI + path)
	if err != nil {
		return nil, fmt.Errorf("look up release: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("look up release %s: HTTP %d", path, resp.StatusCode)
	}
	var release githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return nil, fmt.Errorf("look up release: %w", err)
	}
	return &release, nil
}

// downloadRelease downloads and verifies the archive for this architecture and
// stages its binaries in binDir.
func downloadRelease(release *githubRelease, binDir string) error {
	assetName := fmt.Sprintf("whcms-linux-%s.tar.gz", runtime.GOARCH)
	urls := map[string]string{}
	for _, asset := range release.Assets {
		urls[asset.Name] = asset.BrowserDownloadURL
	}
	for _, name := range []string{assetName, "checksums.txt"} {
		if urls[name] == "" {
			return fmt.Errorf("release %s has no %s", release.TagName, name)
		}
	}

	tmpDir, err := os.MkdirTemp("", "whcms-release-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	fmt.Printf("Downloading %s %s\n", assetName, release.TagName)
	tarball, sums := filepath.Join(tmpDir, assetName), filepath.Join(tmpDir, "checksums.txt")
	if err := download(urls[assetName], tarball); err != nil {
		return err
	}
	if err := download(urls["checksums.txt"], sums); err != nil {
		return err
	}
	checksums, err := os.ReadFile(sums)
	if err != nil {
		return err
	}
	if err := verifyHash(string(checksums), assetName, tarball); err != nil {
		return err
	}
	return stageTarball(tarball, binDir)
}

func download(url, dst string) error {
	client := http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: HTTP %d", url, resp.StatusCode)
	}
	return writeFile(dst, resp.Body, 0o600)
}

func writeFile(dst string, r io.Reader, mode os.FileMode) error {
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, r)
	return errors.Join(err, out.Close())
}

// verifyHash checks filePath against sha256sum-format checksums text.
func verifyHash(checksums, assetName, filePath string) error {
	want := ""
	for _, line := range strings.Split(checksums, "\n") {
		if parts := strings.Fields(line); len(parts) == 2 && strings.TrimPrefix(parts[1], "*") == assetName {
			want = parts[0]
			break
		}
	}
	if want == "" {
		return fmt.Errorf("checksum for %s not found", assetName)
	}

	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("checksum mismatch for %s: expected %s, got %s", assetName, want, got)
	}
	return nil
}

// New binaries are staged as <name>.new and then renamed into place. Writing
// over a running executable, such as this CLI, fails with ETXTBSY.

func stageTarball(tarball, binDir string) error {
	f, err := os.Open(tarball)
	if err != nil {
		return err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}

	missing := map[string]bool{}
	for _, name := range binaries {
		missing[name] = true
	}
	for tr := tar.NewReader(gr); ; {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if header.Typeflag != tar.TypeReg || !missing[header.Name] {
			continue
		}
		if err := writeFile(filepath.Join(binDir, header.Name+".new"), tr, 0o755); err != nil {
			return err
		}
		delete(missing, header.Name)
	}
	if len(missing) > 0 {
		return fmt.Errorf("incomplete release archive, %d of %d binaries missing", len(missing), len(binaries))
	}
	return nil
}

func stageDir(srcDir, binDir string) error {
	for _, name := range binaries {
		src, err := os.Open(filepath.Join(srcDir, name))
		if err != nil {
			return err
		}
		err = writeFile(filepath.Join(binDir, name+".new"), src, 0o755)
		src.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// swapBinaries installs the staged binaries and keeps the old ones as
// <name>.prev for restoreBinaries. It undoes itself when it fails halfway.
func swapBinaries(binDir string) error {
	// A .prev of an earlier update must not be restored over a binary this swap never reached.
	for _, name := range binaries {
		if err := os.Remove(filepath.Join(binDir, name+".prev")); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	for _, name := range binaries {
		path := filepath.Join(binDir, name)
		err := os.Rename(path, path+".prev")
		if err == nil || os.IsNotExist(err) {
			err = os.Rename(path+".new", path)
		}
		if err != nil {
			return errors.Join(err, restoreBinaries(binDir))
		}
	}
	return nil
}

func restoreBinaries(binDir string) error {
	for _, name := range binaries {
		path := filepath.Join(binDir, name)
		if err := os.Rename(path+".prev", path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
