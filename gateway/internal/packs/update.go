package packs

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Update installs the release for exactly the requested channel and client
// version. Previous releases stay available as data, but cannot be selected by
// a stale manifest. It never overlays an existing version directory.
func Update(ctx context.Context, client *http.Client, manifestURL, publicKeyPath, channel, clientVersion, installDir string) (Installed, error) {
	if err := (Release{Channel: channel, ClientVersion: clientVersion, Version: 1}).validate(); err != nil {
		return Installed{}, err
	}
	source, err := parseSourceURL(manifestURL)
	if err != nil {
		return Installed{}, err
	}
	publicKey, err := readKey(publicKeyPath, ed25519.PublicKeySize)
	if err != nil {
		return Installed{}, fmt.Errorf("read verification key: %w", err)
	}
	client = sameOriginClient(client, source)
	response, err := get(ctx, client, source)
	if err != nil {
		return Installed{}, fmt.Errorf("download manifest: %w", err)
	}
	finalURL := response.Request.URL
	raw, err := readLimited(response.Body, maxManifestSize)
	_ = response.Body.Close()
	if err != nil {
		return Installed{}, fmt.Errorf("download manifest: %w", err)
	}
	current, err := verifyManifest(raw, ed25519.PublicKey(publicKey))
	if err != nil {
		return Installed{}, err
	}
	if current.Channel != channel || current.ClientVersion != clientVersion {
		return Installed{}, fmt.Errorf("manifest is for %s/%s, expected %s/%s", current.Channel, current.ClientVersion, channel, clientVersion)
	}
	return install(ctx, client, finalURL, current, installDir)
}

func install(ctx context.Context, client *http.Client, origin *url.URL, current manifest, installDir string) (Installed, error) {
	if installDir == "" {
		return Installed{}, errors.New("installation directory is required")
	}
	base, err := filepath.Abs(installDir)
	if err != nil {
		return Installed{}, err
	}
	if err := os.MkdirAll(base, 0755); err != nil {
		return Installed{}, err
	}
	for _, part := range []string{current.Channel, current.ClientVersion} {
		base = filepath.Join(base, part)
		if err := ensureSubdirectory(base); err != nil {
			return Installed{}, err
		}
	}
	name := "v-" + strconv.FormatUint(current.Version, 10)
	result := Installed{Release: current.Release, Path: filepath.Join(base, name)}
	existing, err := checkInstalled(base, result, current.SHA256)
	if err != nil {
		return Installed{}, err
	}
	if existing {
		return result, nil
	}

	stage, err := os.MkdirTemp(base, ".stage-")
	if err != nil {
		return Installed{}, err
	}
	defer os.RemoveAll(stage)
	packURL := origin.ResolveReference(&url.URL{Path: current.Package})
	if err := downloadAndExtract(ctx, client, packURL, stage, current); err != nil {
		return Installed{}, err
	}
	if err := os.WriteFile(filepath.Join(stage, installMarker), []byte(current.SHA256+"\n"), 0644); err != nil {
		return Installed{}, err
	}
	existing, err = checkInstalled(base, result, current.SHA256)
	if err != nil {
		return Installed{}, err
	}
	if !existing {
		if renameErr := os.Rename(stage, result.Path); renameErr != nil {
			// A concurrent update can finish the same release while this one downloads.
			existing, err = checkInstalled(base, result, current.SHA256)
			if err != nil {
				return Installed{}, err
			}
			if !existing {
				return Installed{}, renameErr
			}
		}
	}
	existing, err = checkInstalled(base, result, current.SHA256)
	if err != nil {
		return Installed{}, err
	}
	if !existing {
		return Installed{}, errors.New("resource installation changed before it could be used")
	}
	return result, nil
}

func checkInstalled(base string, candidate Installed, digest string) (bool, error) {
	dirs, err := os.ReadDir(base)
	if err != nil {
		return false, err
	}
	for _, dir := range dirs {
		suffix, ok := strings.CutPrefix(dir.Name(), "v-")
		if !ok {
			continue
		}
		version, err := strconv.ParseUint(suffix, 10, 64)
		if err != nil || version == 0 || suffix != strconv.FormatUint(version, 10) || !dir.IsDir() {
			return false, fmt.Errorf("invalid installed resource version directory %q", dir.Name())
		}
		if version > candidate.Release.Version {
			return false, fmt.Errorf("resource rollback refused: release %d is already installed", version)
		}
	}
	info, err := os.Lstat(candidate.Path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, errors.New("resource release path is not a real directory")
	}
	raw, err := readSmallFile(filepath.Join(candidate.Path, installMarker), 128)
	if err != nil {
		return false, fmt.Errorf("read installed resource metadata: %w", err)
	}
	if strings.TrimSpace(string(raw)) != digest {
		return false, errors.New("installed resource version has a different package hash")
	}
	return true, nil
}

func downloadAndExtract(ctx context.Context, client *http.Client, source *url.URL, stage string, m manifest) error {
	response, err := get(ctx, client, source)
	if err != nil {
		return fmt.Errorf("download resource package: %w", err)
	}
	defer response.Body.Close()
	if response.ContentLength >= 0 && response.ContentLength != m.Size {
		return errors.New("resource package size did not match manifest")
	}
	archive, err := os.CreateTemp(filepath.Dir(stage), ".download-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	digest := sha256.New()
	size, err := io.Copy(io.MultiWriter(archive, digest), io.LimitReader(response.Body, m.Size+1))
	if err != nil {
		return fmt.Errorf("download resource package: %w", err)
	}
	if size != m.Size || hex.EncodeToString(digest.Sum(nil)) != m.SHA256 {
		return errors.New("resource package size or SHA-256 did not match manifest")
	}
	if err := unpackArchive(archive, size, stage); err != nil {
		return fmt.Errorf("unpack resource package: %w", err)
	}
	return nil
}

func parseSourceURL(value string) (*url.URL, error) {
	source, err := url.Parse(value)
	if err != nil {
		return nil, errors.New("invalid manifest URL")
	}
	host := source.Hostname()
	if host == "" || source.User != nil || source.Fragment != "" || source.Opaque != "" {
		return nil, errors.New("manifest URL must be absolute and have no credentials or fragment")
	}
	if source.Scheme == "https" {
		return source, nil
	}
	if source.Scheme == "http" && net.ParseIP(host).IsLoopback() {
		return source, nil
	}
	return nil, errors.New("manifest URL requires HTTPS or an HTTP loopback IP")
}

func sameOriginClient(client *http.Client, source *url.URL) *http.Client {
	if client == nil {
		client = http.DefaultClient
	}
	scoped := *client
	scoped.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 10 || request.URL.Scheme != source.Scheme ||
			!strings.EqualFold(request.URL.Host, source.Host) || request.URL.User != nil {
			return errors.New("resource redirect left the allowed origin or exceeded the redirect limit")
		}
		if client.CheckRedirect != nil {
			return client.CheckRedirect(request, via)
		}
		return nil
	}
	return &scoped
}

func get(ctx context.Context, client *http.Client, source *url.URL) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, source.String(), nil)
	if err != nil {
		return nil, err
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("unexpected resource HTTP status %d", response.StatusCode)
	}
	return response, nil
}
