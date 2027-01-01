package main

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
)

const verifierPrefix = "pbkdf2-sha256-600000$"

// Only the salted password verifier goes to disk for a user-selected password.
// Basic auth runs on every asset and API call. Cache a process-keyed digest
// after the first successful verification to avoid a slow KDF per request.
type loginCache struct {
	mu       sync.Mutex
	secret   [32]byte
	verified []byte
}

func newLoginCache() *loginCache {
	cache := new(loginCache)
	rand.Read(cache.secret[:])
	return cache
}

func passwordVerifier(pass string) string {
	var salt [16]byte
	rand.Read(salt[:])
	key, err := pbkdf2.Key(sha256.New, pass, salt[:], 600000, 32)
	if err != nil {
		panic(err)
	}
	return verifierPrefix + base64.RawStdEncoding.EncodeToString(append(salt[:], key...))
}

func (s settings) validPassword(pass string) bool {
	if !strings.HasPrefix(s.Password, verifierPrefix) {
		return subtle.ConstantTimeCompare([]byte(pass), []byte(s.Password)) == 1
	}
	if len(pass) > 512 || s.login == nil {
		return false
	}
	cache := s.login
	h := hmac.New(sha256.New, cache.secret[:])
	h.Write([]byte(pass))
	digest := h.Sum(nil)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.verified != nil {
		return hmac.Equal(cache.verified, digest)
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(s.Password, verifierPrefix))
	if err != nil || len(raw) != 48 {
		return false
	}
	key, err := pbkdf2.Key(sha256.New, pass, raw[:16], 600000, 32)
	if err != nil || !hmac.Equal(raw[16:], key) {
		return false
	}
	cache.verified = digest
	return true
}

func (s *settings) loadSecurity() error {
	if s.PasswordFile != "" {
		if err := readConfig(s.PasswordFile, &s.Password); err != nil {
			return err
		}
	}
	if s.KeyFile != "" {
		key, err := os.ReadFile(s.KeyFile)
		if err != nil {
			return err
		}
		s.ManagementKey = strings.TrimSpace(string(key))
		if len(s.ManagementKey) < 32 {
			return errors.New("invalid management key")
		}
	}
	if strings.HasPrefix(s.Password, verifierPrefix) {
		raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(s.Password, verifierPrefix))
		if err != nil || len(raw) != 48 {
			return errors.New("invalid admin password verifier")
		}
		s.login = newLoginCache()
	}
	return nil
}

// Caller holds both registry locks and has rechecked the current login and key.
func (c *center) changeSecurity(next settings, op change) (*nodeConfig, int, error) {
	if next.PasswordFile == "" || next.KeyFile == "" {
		return nil, 500, errors.New("security paths are not configured")
	}
	if !next.validPassword(op.CurrentPassword) {
		return nil, 403, errors.New("Current admin password is incorrect.")
	}
	var err error
	if op.Action == "password" {
		p := op.NewPassword
		if utf8.RuneCountInString(p) < 15 || utf8.RuneCountInString(p) > 128 || strings.ContainsAny(p, "\r\n\x00") {
			return nil, 400, errors.New("Use 15 to 128 characters for your password.")
		}
		if p == op.CurrentPassword || p == next.ManagementKey {
			return nil, 400, errors.New("Choose a new password different from your management key.")
		}
		next.Password = passwordVerifier(p)
		next.login = newLoginCache()
		if !next.validPassword(p) {
			return nil, 500, errors.New("cannot verify new password")
		}
		err = stage(filepath.Dir(next.PasswordFile), next.PasswordFile, func(f *os.File) error {
			return json.NewEncoder(f).Encode(next.Password)
		})
	} else {
		next.ManagementKey = randomSecret()
		err = stage(filepath.Dir(next.KeyFile), next.KeyFile, func(f *os.File) error {
			if err := f.Chmod(0640); err != nil {
				return err
			}
			_, err := fmt.Fprintln(f, next.ManagementKey)
			return err
		})
	}
	if err != nil {
		return nil, 500, err
	}
	c.apply(next)
	return nil, 204, nil
}
