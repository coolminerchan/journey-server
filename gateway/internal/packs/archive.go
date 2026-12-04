package packs

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

func safeComponent(name string) bool {
	if name == "" || name == "." || name == ".." || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") ||
		strings.ContainsAny(name, "\\/:*?\"<>|") || !utf8.ValidString(name) {
		return false
	}
	for _, r := range name {
		if r < 32 {
			return false
		}
	}
	stem, _, _ := strings.Cut(name, ".")
	stem = strings.ToUpper(strings.TrimRight(stem, " "))
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$", "COM¹", "COM²", "COM³", "LPT¹", "LPT²", "LPT³":
		return false
	}
	if len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) &&
		stem[3] >= '0' && stem[3] <= '9' {
		return false
	}
	return true
}

type entryPath struct {
	name      string
	directory bool
	explicit  bool
}

func registerPaths(entries map[string]entryPath, name string, directory bool, makeParent func(string) error) error {
	components := strings.Split(name, "/")
	if len(name) > 4096 || len(components) > 64 {
		return fmt.Errorf("resource path exceeds supported length: %q", name)
	}
	for _, part := range components {
		if !safeComponent(part) || strings.EqualFold(part, installMarker) {
			return fmt.Errorf("unsafe resource path %q", name)
		}
	}
	for i := range components {
		prefix := strings.Join(components[:i+1], "/")
		key := strings.ToUpper(prefix)
		last := i == len(components)-1
		isDirectory := !last || directory
		previous, exists := entries[key]
		if exists && (previous.name != prefix || previous.directory != isDirectory || previous.explicit && last) {
			return fmt.Errorf("conflicting resource path %q", name)
		}
		if !exists && isDirectory && makeParent != nil {
			if err := makeParent(prefix); err != nil {
				return fmt.Errorf("create resource directory %q: %w", prefix, err)
			}
		}
		entries[key] = entryPath{prefix, isDirectory, last || previous.explicit}
	}
	return nil
}

func writeArchive(source string, output io.Writer) (err error) {
	archive := zip.NewWriter(output)
	defer func() { err = errors.Join(err, archive.Close()) }()
	paths := make(map[string]entryPath)
	var entries int
	var total int64
	return filepath.WalkDir(source, func(path string, item fs.DirEntry, err error) error {
		if err != nil || path == source {
			return err
		}
		entries++
		if entries > maxEntries {
			return errors.New("too many files in resource package")
		}
		name, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		info, err := item.Info()
		if err != nil {
			return err
		}
		directory := info.IsDir()
		if !directory && !info.Mode().IsRegular() {
			return fmt.Errorf("resource %q must be a regular file or directory", name)
		}
		if err := registerPaths(paths, name, directory, nil); err != nil {
			return err
		}
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if directory {
			header.Name += "/"
			header.SetMode(os.ModeDir | 0755)
			_, err := archive.CreateHeader(header)
			return err
		}
		if info.Size() < 0 || info.Size() > maxUnpackedSize-total {
			return errors.New("resource package exceeds expanded size limit")
		}
		header.SetMode(0644)
		entry, err := archive.CreateHeader(header)
		if err != nil {
			return err
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		reopened, err := file.Stat()
		if err != nil || !os.SameFile(info, reopened) {
			file.Close()
			return fmt.Errorf("resource %q changed while it was being published", name)
		}
		n, copyErr := io.Copy(entry, io.LimitReader(file, info.Size()+1))
		if err := errors.Join(copyErr, file.Close()); err != nil {
			return err
		}
		if n != info.Size() {
			return fmt.Errorf("resource %q changed while it was being published", name)
		}
		total += n
		return nil
	})
}

func unpackArchive(file *os.File, size int64, destination string) error {
	archive, err := zip.NewReader(file, size)
	if err != nil {
		return err
	}
	if len(archive.File) > maxEntries {
		return errors.New("too many files in resource package")
	}
	paths := make(map[string]entryPath)
	makeDir := func(name string) error {
		// Require a new directory to catch filesystem aliases not visible in ZIP names.
		return os.Mkdir(filepath.Join(destination, filepath.FromSlash(name)), 0755)
	}
	var expanded uint64
	for _, entry := range archive.File {
		mode := entry.Mode()
		directory := mode.Type() == os.ModeDir
		name := strings.TrimSuffix(entry.Name, "/")
		if directory != strings.HasSuffix(entry.Name, "/") ||
			(!directory && !mode.IsRegular()) || entry.NonUTF8 {
			return fmt.Errorf("invalid ZIP entry %q", entry.Name)
		}
		if err := registerPaths(paths, name, directory, makeDir); err != nil {
			return err
		}
		if directory {
			if entry.UncompressedSize64 != 0 {
				return fmt.Errorf("ZIP directory %q contains data", entry.Name)
			}
			continue
		}
		if entry.UncompressedSize64 > maxUnpackedSize-expanded {
			return errors.New("resource package exceeds expanded size limit")
		}
		expanded += entry.UncompressedSize64
		target := filepath.Join(destination, filepath.FromSlash(name))
		if err := unpackFile(entry, target); err != nil {
			return fmt.Errorf("extract resource %q: %w", name, err)
		}
	}
	return nil
}

func unpackFile(entry *zip.File, target string) error {
	from, err := entry.Open()
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	want := int64(entry.UncompressedSize64)
	written, copyErr := io.Copy(to, io.LimitReader(from, want+1))
	if err := errors.Join(copyErr, to.Close()); err != nil {
		return err
	}
	if written != want {
		return errors.New("expanded size differs from ZIP metadata")
	}
	return nil
}
