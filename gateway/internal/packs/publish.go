package packs

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Publish builds a content-addressed ZIP and publishes its signed manifest.
// Use a distinct output directory for each channel and client version.
func Publish(inputDir, outputDir, privateKeyPath string, release Release) error {
	if inputDir == "" || outputDir == "" || privateKeyPath == "" {
		return errors.New("resource source, public directory, and private signing key are required")
	}
	if err := release.validate(); err != nil {
		return err
	}
	source, err := filepath.Abs(inputDir)
	if err != nil {
		return err
	}
	source, err = filepath.EvalSymlinks(source)
	if err != nil {
		return err
	}
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("resource source must be a directory")
	}
	output, err := filepath.Abs(outputDir)
	if err != nil {
		return err
	}
	keyFile, err := filepath.Abs(privateKeyPath)
	if err != nil {
		return err
	}
	keyFile, err = filepath.EvalSymlinks(keyFile)
	if err != nil {
		return err
	}
	if pathContains(source, output) || pathContains(output, source) || pathContains(source, keyFile) || pathContains(output, keyFile) {
		return errors.New("resource source, public directory, and private signing key must be separate")
	}
	seed, err := readKey(keyFile, ed25519.SeedSize)
	if err != nil {
		return fmt.Errorf("read signing key: %w", err)
	}
	privateKey := ed25519.NewKeyFromSeed(seed)
	if err := os.MkdirAll(output, 0755); err != nil {
		return err
	}
	output, err = filepath.EvalSymlinks(output)
	if err != nil {
		return err
	}
	if pathContains(source, output) || pathContains(output, source) || pathContains(output, keyFile) {
		return errors.New("output resolves inside the resource source or contains the signing key")
	}
	lock := filepath.Join(output, ".publish-lock")
	if err := os.Mkdir(lock, 0700); err != nil {
		return fmt.Errorf("lock resource publishing directory: %w", err)
	}
	defer os.Remove(lock)

	packages := filepath.Join(output, "packs")
	if err := ensureSubdirectory(packages); err != nil {
		return err
	}
	staged, err := os.CreateTemp(packages, ".package-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(staged.Name())
	digest := sha256.New()
	buildErr := writeArchive(source, io.MultiWriter(staged, digest))
	err = errors.Join(buildErr, staged.Close())
	if err != nil {
		return err
	}
	info, err = os.Stat(staged.Name())
	if err != nil {
		return err
	}
	m := manifest{
		Schema:  1,
		Release: release,
		SHA256:  hex.EncodeToString(digest.Sum(nil)),
		Size:    info.Size(),
	}
	m.Package = "packs/" + m.SHA256 + ".zip"
	if err := m.validate(); err != nil {
		return err
	}
	current := filepath.Join(output, manifestFile)
	if err := checkPublication(current, m, privateKey.Public().(ed25519.PublicKey)); err != nil {
		return err
	}
	raw, err := signManifest(m, privateKey)
	if err != nil {
		return err
	}
	if err := os.Chmod(staged.Name(), 0644); err != nil {
		return err
	}
	if err := os.Rename(staged.Name(), filepath.Join(output, filepath.FromSlash(m.Package))); err != nil {
		return fmt.Errorf("publish resource ZIP: %w", err)
	}

	tempManifest, err := os.CreateTemp(output, ".manifest-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tempManifest.Name())
	_, writeErr := tempManifest.Write(append(raw, '\n'))
	err = errors.Join(writeErr, tempManifest.Close())
	if err != nil {
		return err
	}
	if err := os.Chmod(tempManifest.Name(), 0644); err != nil {
		return err
	}
	if err := os.Rename(tempManifest.Name(), current); err != nil {
		return fmt.Errorf("publish resource manifest: %w", err)
	}
	return nil
}

func checkPublication(path string, candidate manifest, key ed25519.PublicKey) error {
	raw, err := readSmallFile(path, maxManifestSize)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read current release: %w", err)
	}
	current, err := verifyManifest(raw, key)
	if err != nil {
		return fmt.Errorf("read current release: %w", err)
	}
	if candidate.Channel != current.Channel || candidate.ClientVersion != current.ClientVersion {
		return errors.New("use a separate publishing directory for a new channel or client version")
	}
	if candidate.Version < current.Version {
		return errors.New("refusing to publish an older resource release")
	}
	if candidate.Version == current.Version && candidate.SHA256 != current.SHA256 {
		return errors.New("publish changed content under a new resource version")
	}
	return nil
}

func pathContains(base, candidate string) bool {
	relative, err := filepath.Rel(base, candidate)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(os.PathSeparator))
}

func ensureSubdirectory(path string) error {
	err := os.Mkdir(path, 0755)
	if err == nil {
		return nil
	}
	if !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("directory path %q is not a real directory", path)
	}
	return nil
}
