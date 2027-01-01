// Sign a prepared pair of packages on the release machine only.
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"pc-center/internal/release"
)

func read(path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		log.Fatal(err)
	}
	return data
}
func digest(path string) string { return fmt.Sprintf("%x", sha256.Sum256(read(path))) }

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		log.Fatal(err)
	}
	block, _ := pem.Decode(read(filepath.Join(home, ".config", "pc-center", "node-release.pem")))
	if block == nil {
		log.Fatal("missing release key")
	}
	raw, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		log.Fatal(err)
	}
	key, ok := raw.(ed25519.PrivateKey)
	if !ok || !key.Public().(ed25519.PublicKey).Equal(release.PublicKey()) {
		log.Fatal("wrong signing key")
	}
	m := release.Manifest{Version: release.Version,
		Linux:   release.Package{Archive: digest("dist/pc-node-linux-x64.tar.gz"), Binary: digest("dist/linux-amd64/pc-relay")},
		Windows: release.Package{Archive: digest("dist/pc-node-windows-x64.zip"), Binary: digest("dist/windows-amd64/pc-relay.exe")},
	}
	b, err := json.MarshalIndent(release.Signed{Manifest: m, Signature: ed25519.Sign(key, m.Payload())}, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	if _, err := release.Verify(b, release.PublicKey()); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("dist/version.json", append(b, '\n'), 0644); err != nil {
		log.Fatal(err)
	}
}
