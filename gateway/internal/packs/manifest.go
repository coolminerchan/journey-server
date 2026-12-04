// Package packs publishes and installs signed resource releases.
package packs

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

const (
	manifestFile    = "manifest.json"
	installMarker   = ".overfield-package.sha256"
	maxManifestSize = 64 << 10
	maxArchiveSize  = 16 << 30
	maxUnpackedSize = 32 << 30
	maxEntries      = 100_000
)

var releaseName = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$")

type Release struct {
	Channel       string `json:"channel"`
	ClientVersion string `json:"client_version"`
	Version       uint64 `json:"version"`
}

type Installed struct {
	Release Release
	Path    string
}

type manifest struct {
	Schema int `json:"schema"`
	Release
	Package string `json:"package"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
}

type envelope struct {
	Manifest  json.RawMessage `json:"manifest"`
	Signature string          `json:"signature"`
}

func (r Release) validate() error {
	for _, name := range []string{r.Channel, r.ClientVersion} {
		if !releaseName.MatchString(name) || !safeComponent(name) {
			return fmt.Errorf("invalid channel or client version %q", name)
		}
	}
	if r.Version == 0 {
		return errors.New("release version must be positive")
	}
	return nil
}

func (m manifest) validate() error {
	if m.Schema != 1 {
		return fmt.Errorf("unsupported manifest schema %d", m.Schema)
	}
	if err := m.Release.validate(); err != nil {
		return err
	}
	digest, err := hex.DecodeString(m.SHA256)
	if err != nil || len(digest) != 32 || hex.EncodeToString(digest) != m.SHA256 {
		return errors.New("invalid package SHA-256")
	}
	if m.Package != "packs/"+m.SHA256+".zip" {
		return errors.New("manifest package path does not match its SHA-256")
	}
	if m.Size <= 0 || m.Size > maxArchiveSize {
		return errors.New("manifest package size is outside the supported range")
	}
	return nil
}

func signManifest(m manifest, privateKey ed25519.PrivateKey) ([]byte, error) {
	body, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return json.Marshal(envelope{
		Manifest:  body,
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(privateKey, body)),
	})
}

func verifyManifest(raw []byte, publicKey ed25519.PublicKey) (manifest, error) {
	var signed envelope
	if err := decodeJSON(raw, &signed); err != nil {
		return manifest{}, fmt.Errorf("decode signed manifest: %w", err)
	}
	signature, err := base64.StdEncoding.DecodeString(signed.Signature)
	if err != nil || !ed25519.Verify(publicKey, signed.Manifest, signature) {
		return manifest{}, errors.New("resource manifest signature is invalid")
	}
	var result manifest
	if err := decodeJSON(signed.Manifest, &result); err != nil {
		return manifest{}, fmt.Errorf("decode resource manifest: %w", err)
	}
	return result, result.validate()
}

func decodeJSON(raw []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("unexpected data after JSON")
	}
	return nil
}

// GenerateKeys creates a pair of new key files. The private file belongs off the
// download server; clients pin the public file.
func GenerateKeys(privatePath, publicPath string) error {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	if err := writeKey(privatePath, privateKey.Seed(), 0600); err != nil {
		return fmt.Errorf("write signing key: %w", err)
	}
	if err := writeKey(publicPath, publicKey, 0644); err != nil {
		_ = os.Remove(privatePath)
		return fmt.Errorf("write verification key: %w", err)
	}
	return nil
}

func writeKey(path string, key []byte, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, writeErr := io.WriteString(file, base64.StdEncoding.EncodeToString(key)+"\n")
	err = errors.Join(writeErr, file.Close())
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

func readKey(path string, expectedSize int) ([]byte, error) {
	raw, err := readSmallFile(path, 256)
	if err != nil {
		return nil, err
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(key) != expectedSize {
		return nil, errors.New("invalid Ed25519 key")
	}
	return key, nil
}

func readSmallFile(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return readLimited(file, limit)
}

func readLimited(reader io.Reader, limit int64) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err == nil && int64(len(raw)) > limit {
		err = errors.New("file exceeds size limit")
	}
	return raw, err
}
