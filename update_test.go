package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"pc-center/internal/release"
)

func fakePackage(t *testing.T, platform string, bin []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	if platform == "windows" {
		z := zip.NewWriter(&out)
		entry, err := z.Create("pc-relay.exe")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(bin); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
	} else {
		gz := gzip.NewWriter(&out)
		w := tar.NewWriter(gz)
		if err := w.WriteHeader(&tar.Header{Name: "pc-relay", Size: int64(len(bin)), Mode: 0755}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(bin); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return out.Bytes()
}

func TestUpdates(t *testing.T) {
	key, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, platform := range []string{"linux", "windows"} {
		t.Run(platform, func(t *testing.T) {
			bin := []byte("test executable")
			pkg := fakePackage(t, platform, bin)
			digest := func(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
			good := release.Package{Archive: digest(pkg), Binary: digest(bin)}
			sign := func(version string, p release.Package) []byte {
				m := release.Manifest{Version: version, Linux: p, Windows: p}
				msg, err := json.Marshal(release.Signed{Manifest: m, Signature: ed25519.Sign(private, m.Payload())})
				if err != nil {
					t.Fatal(err)
				}
				return msg
			}
			var metadata atomic.Value
			var downloads atomic.Int32
			metadata.Store(sign("2.0.0", good))
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.URL.RawQuery != "" {
					t.Error("unexpected credentials on update request")
				}
				if r.URL.Path == "/version.json" {
					w.Write(metadata.Load().([]byte))
					return
				}
				if !strings.Contains(r.URL.Path, "pc-node-"+platform+"-x64.") {
					t.Error("unexpected archive", r.URL)
				}
				downloads.Add(1)
				w.Write(pkg)
			}))
			defer s.Close()
			u := updater{dir: t.TempDir(), base: s.URL + "/", key: key, platform: platform}
			ctx := t.Context()
			if v, err := u.selectVersion(ctx, false); err != nil || v.version != release.Version || downloads.Load() != 0 {
				t.Fatal("check-only mode installed a release", v, err)
			}
			chosen, err := u.selectVersion(ctx, true)
			if err != nil || chosen.version != "2.0.0" {
				t.Fatal(chosen, err)
			}
			if data, err := os.ReadFile(chosen.path); err != nil || !bytes.Equal(data, bin) {
				t.Fatal("wrong executable")
			}
			for _, v := range []string{"2.0.0", "1.99.0"} {
				metadata.Store(sign(v, good))
				if got, err := u.selectVersion(ctx, true); err != nil || got != chosen || downloads.Load() != 1 {
					t.Fatal("downgrade or unnecessary update", got, err)
				}
			}
			for _, invalid := range [][]byte{
				bytes.Replace(sign("2.0.1", good), []byte("2.0.1"), []byte("9.0.0"), 1),
				sign("2.0.1", release.Package{Archive: digest(nil), Binary: good.Binary}),
				sign("2.0.1", release.Package{Archive: good.Archive, Binary: digest(nil)}),
				sign("../other", good),
			} {
				metadata.Store(invalid)
				if got, err := u.selectVersion(ctx, true); err == nil || got != chosen {
					t.Fatal("bad update accepted", got, err)
				}
			}
			s.Close()
			if got, err := u.selectVersion(ctx, true); err == nil || got != chosen {
				t.Fatal("offline fallback failed", got, err)
			}
			if err := os.WriteFile(chosen.path, []byte("corrupt"), 0700); err != nil {
				t.Fatal(err)
			}
			if got, err := u.installed(); err == nil || got.path != "" {
				t.Fatal("cached binary not checked")
			}
			if err := os.WriteFile(filepath.Join(u.dir, "active.json"), []byte("{}"), 0600); err != nil {
				t.Fatal(err)
			}
			if got, err := u.installed(); err == nil || got.path != "" {
				t.Fatal("cached manifest not checked")
			}
		})
	}
}

func TestVersions(t *testing.T) {
	if release.Number("1.10.0") <= release.Number("1.9.99") || release.Number(release.Version) < 0 {
		t.Fatal("invalid ordering")
	}
	for _, v := range []string{"v1.0.0", "1.0", "1.01.1", "1.0.1-beta", "65536.0.0", "/../"} {
		if release.Number(v) >= 0 {
			t.Fatal("invalid version accepted", v)
		}
	}
}
