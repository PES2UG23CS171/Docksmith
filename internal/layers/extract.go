package layers

import (
	"archive/tar"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func ExtractTar(tarPath, destDir string) error {
	file, err := os.Open(tarPath)
	if err != nil {
		return err
	}
	defer file.Close()

	tr := tar.NewReader(file)

	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}

		name := strings.TrimPrefix(header.Name, "./")
		if name == "" {
			continue
		}

		target := filepath.Join(destDir, filepath.FromSlash(name))

		cleanDest := filepath.Clean(destDir)
		cleanTarget := filepath.Clean(target)
		if !strings.HasPrefix(cleanTarget, cleanDest+string(filepath.Separator)) && cleanTarget != cleanDest {
			return fmt.Errorf("invalid path in tar: %s", header.Name)
		}

		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, os.FileMode(header.Mode)); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_RDWR|os.O_TRUNC, os.FileMode(header.Mode))
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return err
			}
			f.Close()
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			os.Remove(target) // ignore error
			// Convert absolute symlinks to relative for chroot compatibility
			linkname := header.Linkname
			if filepath.IsAbs(linkname) {
				// For absolute symlinks, convert to relative paths
				symDir := filepath.Clean(filepath.Dir(name))
				linkDir := filepath.Clean(filepath.Dir(linkname))
				linkBase := filepath.Base(linkname)
				
				// Normalize paths for comparison
				symDirNorm := filepath.Clean("/" + symDir)
				linkDirNorm := filepath.Clean("/" + linkDir)
				
				// If both symlink and target are in the same directory, make it relative to just the basename
				if symDirNorm == linkDirNorm {
					linkname = linkBase
				} else {
					// Otherwise try to calculate relative path from symlink to target
					relPath, err := filepath.Rel(symDir, linkname)
					if err == nil && !filepath.IsAbs(relPath) {
						linkname = relPath
					}
				}
			}
			if err := os.Symlink(linkname, target); err != nil {
				return err
			}
		case tar.TypeLink:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			os.Remove(target) // ignore error

			linkTarget := filepath.Join(destDir, filepath.FromSlash(strings.TrimPrefix(header.Linkname, "./")))

			cleanLinkTarget := filepath.Clean(linkTarget)
			if !strings.HasPrefix(cleanLinkTarget, cleanDest+string(filepath.Separator)) && cleanLinkTarget != cleanDest {
				return fmt.Errorf("invalid link target path in tar: %s", header.Linkname)
			}

			if err := os.Link(linkTarget, target); err != nil {
				return err
			}
		}
	}

	return nil
}
