package builder

import (
	"archive/tar"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type TarEntry struct {
	ArchivePath string
	HostPath    string
	IsDir       bool
	Mode        os.FileMode
}

func CreateLayerTar(entries []TarEntry, dest string) (string, int64, error) {
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].ArchivePath < entries[j].ArchivePath
	})

	err := os.MkdirAll(filepath.Dir(dest), 0755)
	if err != nil {
		return "", 0, err
	}

	tmpFile, err := os.CreateTemp(filepath.Dir(dest), "layer-*.tar")
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(tmpFile.Name())

	hasher := sha256.New()
	mw := io.MultiWriter(tmpFile, hasher)
	tw := tar.NewWriter(mw)

	for _, entry := range entries {
		var size int64
		if !entry.IsDir {
			fi, err := os.Stat(entry.HostPath)
			if err != nil {
				tw.Close()
				tmpFile.Close()
				return "", 0, err
			}
			size = fi.Size()
		}

		hdr := &tar.Header{
			Name:       strings.TrimPrefix(entry.ArchivePath, "/"), // don't write absolute paths
			Mode:       int64(entry.Mode),
			Size:       size,
			Typeflag:   tar.TypeReg,
			ModTime:    time.Time{}, // zeroed
			AccessTime: time.Time{}, // zeroed
			ChangeTime: time.Time{}, // zeroed
		}
		if entry.IsDir {
			hdr.Typeflag = tar.TypeDir
		}

		if err := tw.WriteHeader(hdr); err != nil {
			tw.Close()
			tmpFile.Close()
			return "", 0, err
		}

		if !entry.IsDir {
			f, err := os.Open(entry.HostPath)
			if err != nil {
				tw.Close()
				tmpFile.Close()
				return "", 0, err
			}
			_, err = io.Copy(tw, f)
			f.Close()
			if err != nil {
				tw.Close()
				tmpFile.Close()
				return "", 0, err
			}
		}
	}

	if err := tw.Close(); err != nil {
		tmpFile.Close()
		return "", 0, err
	}

	size, err := tmpFile.Seek(0, io.SeekCurrent)
	if err != nil {
		tmpFile.Close()
		return "", 0, err
	}
	tmpFile.Close()

	if err := os.Rename(tmpFile.Name(), dest); err != nil {
		return "", 0, err
	}

	return fmt.Sprintf("sha256:%x", hasher.Sum(nil)), size, nil
}

func HashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256:%x", h.Sum(nil)), nil
}

func GlobFiles(base, pattern string) ([]string, error) {
	var matches []string
	err := filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(base, path)
		if err != nil || rel == "." {
			return nil
		}

		// handle ** by essentially checking string match using naive approach for simplicity
		p := strings.ReplaceAll(pattern, "**", "*")
		matched, _ := filepath.Match(p, rel)

		// If ** was the prefix, it matches anywhere
		if strings.HasPrefix(pattern, "**") && !matched {
			if len(pattern) > 2 {
				suffix := pattern[2:]
				if strings.HasSuffix(rel, strings.TrimPrefix(suffix, "/")) {
					matched = true
				}
			}
		}
		// If ** is suffix
		if strings.HasSuffix(pattern, "**") && !matched {
			prefix := pattern[:len(pattern)-2]
			if strings.HasPrefix(rel, strings.TrimSuffix(prefix, "/")) {
				matched = true
			}
		}

		if matched || strings.HasPrefix(filepath.ToSlash(rel), strings.TrimSuffix(p, "*")) {
			matches = append(matches, rel)
		}
		return nil
	})
	return matches, err
}

func CollectDirEntries(hostDir, archivePrefix string) ([]TarEntry, error) {
	var entries []TarEntry
	err := filepath.WalkDir(hostDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(hostDir, path)
		if err != nil || rel == "." {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		entries = append(entries, TarEntry{
			ArchivePath: filepath.Join(archivePrefix, rel),
			HostPath:    path,
			IsDir:       d.IsDir(),
			Mode:        info.Mode(),
		})
		return nil
	})
	return entries, err
}
