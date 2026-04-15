package layers

import (
	"archive/tar"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ExtractTar extracts a tar archive into destDir.
// It first tries Go's native tar reader; if that fails (e.g. GNU extensions),
// it falls back to the system tar binary for maximum Docker-layer compatibility.
func ExtractTar(tarPath, destDir string) error {
	err := extractTarGo(tarPath, destDir)
	if err != nil {
		// Fallback: system tar handles GNU/pax formats Docker produces
		return extractTarSystem(tarPath, destDir)
	}
	return nil
}

func extractTarSystem(tarPath, destDir string) error {
	cmd := exec.Command("tar", "--no-same-owner", "-xf", tarPath, "-C", destDir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("system tar failed on %s: %w\n%s", tarPath, err, string(out))
	}
	return nil
}

func extractTarGo(tarPath, destDir string) error {
	file, err := os.Open(tarPath)
	if err != nil {
		return err
	}
	defer file.Close()

	tr := tar.NewReader(file)
	cleanDest := filepath.Clean(destDir)

	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}

		// Strip leading "./" and absolute "/" prefixes
		name := strings.TrimPrefix(header.Name, "./")
		name = strings.TrimPrefix(name, "/")
		if name == "" {
			continue
		}

		// Skip Docker whiteout files
		base := filepath.Base(name)
		if strings.HasPrefix(base, ".wh.") {
			continue
		}

		target := filepath.Join(destDir, filepath.FromSlash(name))

		// Path traversal check — skip (not fatal) malicious entries
		cleanTarget := filepath.Clean(target)
		if !strings.HasPrefix(cleanTarget, cleanDest+string(filepath.Separator)) && cleanTarget != cleanDest {
			continue
		}

		switch header.Typeflag {
		case tar.TypeDir:
			mode := os.FileMode(header.Mode)
			if mode&0700 != 0700 {
				mode |= 0700
			}
			if err := os.MkdirAll(target, mode); err != nil {
				return err
			}

		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			mode := os.FileMode(header.Mode)
			if mode == 0 {
				mode = 0644
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_RDWR|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return err
			}
			f.Close()

		case tar.TypeSymlink:
			// Symlinks to absolute paths (like /bin/busybox) are valid inside chroot
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			os.Remove(target)
			if err := os.Symlink(header.Linkname, target); err != nil {
				continue // best-effort
			}

		case tar.TypeLink:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			os.Remove(target)

			linkName := strings.TrimPrefix(header.Linkname, "./")
			linkName = strings.TrimPrefix(linkName, "/")
			linkTarget := filepath.Join(destDir, filepath.FromSlash(linkName))

			cleanLinkTarget := filepath.Clean(linkTarget)
			if !strings.HasPrefix(cleanLinkTarget, cleanDest+string(filepath.Separator)) && cleanLinkTarget != cleanDest {
				continue
			}

			if err := os.Link(linkTarget, target); err != nil {
				continue // best-effort if link target not yet extracted
			}
		}
	}

	return nil
}
