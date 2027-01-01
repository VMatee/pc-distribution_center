// Package release defines the signed GitHub node update format.
package release

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"strconv"
	"strings"
)

const Version = "1.1.0"

//go:embed signing.pub
var signingKey []byte

func PublicKey() ed25519.PublicKey {
	block, _ := pem.Decode(signingKey)
	k, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		panic(err)
	}
	return k.(ed25519.PublicKey)
}

type Package struct {
	Archive string `json:"archive_sha256"`
	Binary  string `json:"binary_sha256"`
}

type Manifest struct {
	Version string  `json:"version"`
	Linux   Package `json:"linux_amd64"`
	Windows Package `json:"windows_amd64"`
}

type Signed struct {
	Manifest
	Signature []byte `json:"signature"`
}

func (m Manifest) Payload() []byte {
	b, _ := json.Marshal(m)
	return append([]byte("pc-center/node-release/v1\n"), b...)
}

func Verify(data []byte, key ed25519.PublicKey) (Manifest, error) {
	var s Signed
	if json.Unmarshal(data, &s) != nil || Number(s.Version) < 0 ||
		!ed25519.Verify(key, s.Payload(), s.Signature) {
		return Manifest{}, errors.New("invalid node release or signature")
	}
	for _, hash := range []string{s.Linux.Archive, s.Linux.Binary, s.Windows.Archive, s.Windows.Binary} {
		if _, err := hex.DecodeString(hash); err != nil || len(hash) != sha256.Size*2 {
			return Manifest{}, errors.New("invalid release digest")
		}
	}
	return s.Manifest, nil
}

// Number orders stable major.minor.patch versions and rejects all other strings.
func Number(v string) int64 {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return -1
	}
	var value int64
	for _, part := range parts {
		n, err := strconv.ParseUint(part, 10, 16)
		if err != nil || strconv.FormatUint(n, 10) != part {
			return -1
		}
		value = value<<16 | int64(n)
	}
	return value
}
