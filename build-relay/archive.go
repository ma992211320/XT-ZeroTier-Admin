package main

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const maxExpanded uint64 = 4 << 30
const maxFiles = 100000

func archivePath(name string) (string, error) {
	if strings.ContainsAny(name, "\\:\x00") || strings.HasPrefix(name, "/") {
		return "", errors.New("unsafe archive path")
	}
	name = strings.TrimSuffix(name, "/")
	if name == "" || path.Clean(name) != name || name == "." || name == ".." || strings.HasPrefix(name, "../") {
		return "", errors.New("unsafe archive path")
	}
	for _, part := range strings.Split(name, "/") {
		if strings.TrimRight(part, ". ") != part || strings.ContainsAny(part, `<>"|?*`) {
			return "", errors.New("path is not portable")
		}
		for _, c := range part {
			if c < 32 {
				return "", errors.New("control character in path")
			}
		}
		stem := strings.ToUpper(strings.SplitN(part, ".", 2)[0])
		if stem == "CON" || stem == "PRN" || stem == "AUX" || stem == "NUL" || (len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) && stem[3] >= '0' && stem[3] <= '9') {
			return "", errors.New("reserved Windows path")
		}
	}
	return name, nil
}
func checkZip(files []*zip.File) error {
	if len(files) > maxFiles {
		return errors.New("too many archive entries")
	}
	var expanded uint64
	seen := map[string]bool{}
	for _, f := range files {
		name, err := archivePath(f.Name)
		if err != nil {
			return fmt.Errorf("%s: %w", f.Name, err)
		}
		if f.Mode()&os.ModeSymlink != 0 || (!f.Mode().IsRegular() && !f.FileInfo().IsDir()) {
			return errors.New("links and special files are not supported")
		}
		key := strings.ToLower(name)
		if _, ok := seen[key]; ok {
			return errors.New("duplicate archive path")
		}
		seen[key] = f.FileInfo().IsDir()
		if f.UncompressedSize64 > maxExpanded-expanded {
			return errors.New("expanded archive exceeds 4 GiB")
		}
		expanded += f.UncompressedSize64
	}
	for name := range seen {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if directory, ok := seen[parent]; ok && !directory {
				return errors.New("file used as parent directory")
			}
		}
	}
	return nil
}
func validateZip(file string) error {
	r, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer r.Close()
	return checkZip(r.File)
}
func extractZip(file, destination string) error {
	r, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer r.Close()
	if err := checkZip(r.File); err != nil {
		return err
	}
	// Only extract into a newly-created directory, never follow existing paths.
	if err := os.Mkdir(destination, 0700); err != nil {
		return err
	}
	for _, entry := range r.File {
		target := filepath.Join(destination, filepath.FromSlash(entry.Name))
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0700); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		mode := fs.FileMode(0600) | (entry.Mode().Perm() & 0100)
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		in, err := entry.Open()
		if err != nil {
			out.Close()
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(in, int64(entry.UncompressedSize64)+1))
		in.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if uint64(n) != entry.UncompressedSize64 {
			return errors.New("archive size mismatch")
		}
	}
	return nil
}

var excludedDirs = map[string]bool{".git": true, ".svn": true, "node_modules": true, "__pycache__": true, ".aws": true, ".ssh": true, ".codex": true, ".agents": true}

// Source snapshots include only the directory explicitly supplied by the caller.
func zipSource(source, destination string) error {
	return writeArchive(destination, func(z *zip.Writer) error {
		return filepath.WalkDir(source, func(file string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if file == source {
				return nil
			}
			if file == destination {
				return nil
			}
			if excludedDirs[entry.Name()] {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if entry.Name() == ".env" || strings.HasPrefix(entry.Name(), ".env.") {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if info.Mode()&os.ModeSymlink != 0 || (!info.Mode().IsRegular() && !info.IsDir()) {
				return fmt.Errorf("source contains a link or special file: %s", file)
			}
			rel, err := filepath.Rel(source, file)
			if err != nil {
				return err
			}
			if _, err := archivePath(filepath.ToSlash(rel)); err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			return addFile(z, file, filepath.ToSlash(rel))
		})
	})
}
func writeArchive(file string, fill func(*zip.Writer) error) error {
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	z := zip.NewWriter(f)
	err = fill(z)
	zipErr := z.Close()
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if zipErr != nil {
		return zipErr
	}
	return closeErr
}
func addFile(z *zip.Writer, file, name string) error {
	in, err := os.Open(file)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("archive input must be a regular file")
	}
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	header.Name, header.Method = name, zip.Deflate
	out, err := z.CreateHeader(header)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return err
}
