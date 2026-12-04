package packs

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
)

// VerifyPublished checks a locally published release against the key players
// trust, including the exact bytes that the download endpoint will serve.
func VerifyPublished(directory, publicKeyPath string) (Release, error) {
	key, err := readKey(publicKeyPath, ed25519.PublicKeySize)
	if err != nil {
		return Release{}, fmt.Errorf("read verification key: %w", err)
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return Release{}, err
	}
	defer root.Close()
	metadata, err := root.Open(manifestFile)
	if err != nil {
		return Release{}, err
	}
	defer metadata.Close()
	raw, err := readLimited(metadata, maxManifestSize)
	if err != nil {
		return Release{}, err
	}
	release, err := verifyManifest(raw, ed25519.PublicKey(key))
	if err != nil {
		return Release{}, err
	}
	file, err := root.Open(release.Package)
	if err != nil {
		return Release{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return Release{}, err
	}
	if !info.Mode().IsRegular() || info.Size() != release.Size {
		return Release{}, errors.New("published pack size does not match signed manifest")
	}
	digest := sha256.New()
	n, err := io.Copy(digest, io.LimitReader(file, release.Size+1))
	if err != nil {
		return Release{}, err
	}
	if n != release.Size || hex.EncodeToString(digest.Sum(nil)) != release.SHA256 {
		return Release{}, errors.New("published pack digest does not match signed manifest")
	}
	return release.Release, nil
}
