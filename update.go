package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"pc-center/internal/release"
)

const releaseURL = "https://raw.githubusercontent.com/VMatee/pc-distribution_center/main/downloads/"
const maxArchive = 16 << 20
const maxExecutable = 32 << 20

type updater struct {
	dir, base, platform string
	key                 ed25519.PublicKey
}
type installation struct{ version, path string }

func nodeUpdater() (updater, error) {
	dir := os.Getenv("STATE_DIRECTORY")
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return updater{}, err
		}
		dir = filepath.Join(base, "pc-center-node")
	}
	if runtime.GOARCH != "amd64" || (runtime.GOOS != "linux" && runtime.GOOS != "windows") {
		return updater{}, errors.New("no update package for this platform")
	}
	return updater{filepath.Join(dir, "updates"), releaseURL, runtime.GOOS, release.PublicKey()}, nil
}

func (u updater) files(m release.Manifest) (string, string, release.Package) {
	if u.platform == "windows" {
		return "pc-node-windows-x64.zip", "pc-relay.exe", m.Windows
	}
	return "pc-node-linux-x64.tar.gz", "pc-relay", m.Linux
}

// GitHub never receives node headers, tokens, configuration or local port numbers.
func (u updater) fetch(ctx context.Context, file string, limit int64, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.base+file, nil)
	if err != nil {
		return nil, err
	}
	c := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub returned HTTP %d for %s", res.StatusCode, file)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if int64(len(data)) > limit {
		return nil, errors.New("update file is too large")
	}
	return data, err
}

func digestOK(r io.Reader, want string) bool {
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(r, maxExecutable+1))
	return err == nil && n > 0 && n <= maxExecutable && fmt.Sprintf("%x", hash.Sum(nil)) == want
}

// Recheck both the signature and the local executable before every handoff.
func (u updater) installed() (installation, error) {
	bundled := installation{version: release.Version}
	manifestPath := filepath.Join(u.dir, "active.json")
	f, err := os.Open(manifestPath)
	if os.IsNotExist(err) {
		return bundled, nil
	}
	if err != nil {
		return bundled, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 8193))
	if err != nil || len(data) > 8192 {
		return bundled, errors.New("could not read local release metadata")
	}
	m, err := release.Verify(data, u.key)
	if err != nil {
		return bundled, err
	}
	if release.Number(m.Version) <= release.Number(release.Version) {
		return bundled, nil
	}
	_, exe, pkg := u.files(m)
	path := filepath.Join(u.dir, m.Version+"-"+exe)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return bundled, errors.New("missing cached executable")
	}
	bin, err := os.Open(path)
	if err != nil {
		return bundled, err
	}
	defer bin.Close()
	if !digestOK(bin, pkg.Binary) {
		return bundled, errors.New("cached executable checksum mismatch")
	}
	return installation{m.Version, path}, nil
}

// Copy only the expected executable. Never unpack archive paths or replace node.json.
func extract(data []byte, exe string, dst io.Writer) error {
	copyBin := func(r io.Reader, size int64) error {
		if size <= 0 || size > maxExecutable {
			return errors.New("invalid executable size")
		}
		_, err := io.CopyN(dst, r, size)
		return err
	}
	if exe == "pc-relay.exe" {
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return err
		}
		for _, entry := range z.File {
			if entry.Name == exe && entry.Mode().IsRegular() {
				r, err := entry.Open()
				if err != nil {
					return err
				}
				defer r.Close()
				return copyBin(r, int64(entry.UncompressedSize64))
			}
		}
	} else {
		r, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return err
		}
		defer r.Close()
		tr := tar.NewReader(io.LimitReader(r, 2*maxExecutable))
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			if h.Name == exe && h.Typeflag == tar.TypeReg {
				return copyBin(tr, h.Size)
			}
		}
	}
	return errors.New("node executable not found in archive")
}

func stage(dir, target string, write func(*os.File) error) error {
	tmp, err := os.CreateTemp(dir, ".pending-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = write(tmp)
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), target)
}

func (u updater) install(ctx context.Context, m release.Manifest, signed []byte) (installation, error) {
	archive, exe, pkg := u.files(m)
	data, err := u.fetch(ctx, archive, maxArchive, 45*time.Second)
	if err != nil {
		return installation{}, err
	}
	if !digestOK(bytes.NewReader(data), pkg.Archive) {
		return installation{}, errors.New("archive checksum mismatch")
	}
	if err := os.MkdirAll(u.dir, 0700); err != nil {
		return installation{}, err
	}
	path := filepath.Join(u.dir, m.Version+"-"+exe)
	err = stage(u.dir, path, func(f *os.File) error {
		hash := sha256.New()
		if err := extract(data, exe, io.MultiWriter(f, hash)); err != nil {
			return err
		}
		if fmt.Sprintf("%x", hash.Sum(nil)) != pkg.Binary {
			return errors.New("executable checksum mismatch")
		}
		return f.Chmod(0700)
	})
	if err != nil {
		return installation{}, err
	}
	err = stage(u.dir, filepath.Join(u.dir, "active.json"), func(f *os.File) error {
		_, err := f.Write(signed)
		return err
	})
	if err != nil {
		return installation{}, err
	}
	return installation{m.Version, path}, nil
}

// A failed check or interrupted installation leaves the current selection usable.
func (u updater) selectVersion(ctx context.Context, apply bool) (installation, error) {
	current, err := u.installed()
	if err != nil {
		log.Printf("ignoring cached update: %v", err)
	}
	data, err := u.fetch(ctx, "version.json", 8192, 5*time.Second)
	if err != nil {
		return current, err
	}
	m, err := release.Verify(data, u.key)
	if err != nil {
		return current, err
	}
	log.Printf("node agent %s · GitHub %s", current.version, m.Version)
	if release.Number(m.Version) <= release.Number(current.version) {
		return current, nil
	}
	if !apply {
		log.Print("update available on node restart")
		return current, nil
	}
	log.Printf("installing verified release %s", m.Version)
	next, err := u.install(ctx, m, data)
	if err != nil {
		return current, err
	}
	return next, nil
}

func startNode(config string, cfg nodeConfig) error {
	u, err := nodeUpdater()
	if err == nil {
		var selected installation
		selected, err = u.selectVersion(context.Background(), true)
		if err != nil {
			log.Printf("update unavailable (%v), starting %s", err, selected.version)
		}
		if selected.path != "" {
			// Keep the original launcher so Windows never needs to replace a running EXE.
			if err := launchNode(selected.path, config); err == nil {
				return nil
			} else {
				log.Printf("cannot start updated node (%v), using bundled agent", err)
			}
		}
	} else {
		log.Print("update unavailable: ", err)
	}
	cfg.run(context.Background())
	return nil
}
