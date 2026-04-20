package main

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"docksmith/internal/image"
)

func importBase(store *image.Store, nameTag, tarPath string) error {
	tempDir, err := os.MkdirTemp("", "docksmith-import-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tempDir)

	f, err := os.Open(tarPath)
	if err != nil {
		return err
	}
	defer f.Close()
	tr := tar.NewReader(f)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		target := filepath.Join(tempDir, filepath.FromSlash(hdr.Name))
		if hdr.Typeflag == tar.TypeDir {
			os.MkdirAll(target, 0755)
		} else if hdr.Typeflag == tar.TypeReg {
			os.MkdirAll(filepath.Dir(target), 0755)
			outFile, _ := os.Create(target)
			io.Copy(outFile, tr)
			outFile.Close()
		}
	}

	manifestData, err := os.ReadFile(filepath.Join(tempDir, "manifest.json"))
	if err != nil {
		return err
	}

	type dockerManifest struct {
		Config string   `json:"Config"`
		Layers []string `json:"Layers"`
	}
	var dm []dockerManifest
	json.Unmarshal(manifestData, &dm)
	if len(dm) == 0 {
		return fmt.Errorf("invalid manifest")
	}

	configData, _ := os.ReadFile(filepath.Join(tempDir, dm[0].Config))
	var dockerConfig struct {
		Config struct {
			Env        []string `json:"Env"`
			Cmd        []string `json:"Cmd"`
			WorkingDir string   `json:"WorkingDir"`
		} `json:"config"`
	}
	json.Unmarshal(configData, &dockerConfig)

	var layers []image.LayerEntry
	for _, lPath := range dm[0].Layers {
		lFile, _ := os.Open(filepath.Join(tempDir, lPath))
		h := sha256.New()
		io.Copy(h, lFile)
		digestHex := fmt.Sprintf("%x", h.Sum(nil))
		digest := "sha256:" + digestHex
		lFile.Close()

		fi, _ := os.Stat(filepath.Join(tempDir, lPath))

		destPath := store.LayerPath(digest)
		if !store.LayerExists(digest) {
			os.MkdirAll(filepath.Dir(destPath), 0755)
			in, _ := os.Open(filepath.Join(tempDir, lPath))
			out, _ := os.Create(destPath)
			io.Copy(out, in)
			in.Close()
			out.Close()
		}

		layers = append(layers, image.LayerEntry{
			Digest:    digest,
			Size:      fi.Size(),
			CreatedBy: "import",
		})
	}

	parts := strings.SplitN(nameTag, ":", 2)
	tag := "latest"
	if len(parts) == 2 {
		tag = parts[1]
	}

	manifest := &image.Manifest{
		Name:    parts[0],
		Tag:     tag,
		Created: store.NowISO(),
		Config: image.Config{
			Env:        dockerConfig.Config.Env,
			Cmd:        dockerConfig.Config.Cmd,
			WorkingDir: dockerConfig.Config.WorkingDir,
		},
		Layers: layers,
	}

	if manifest.Config.WorkingDir == "" {
		manifest.Config.WorkingDir = "/"
	}

	return store.SaveManifest(manifest)
}
