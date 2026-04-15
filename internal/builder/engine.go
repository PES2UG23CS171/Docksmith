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

	"docksmith/internal/cache"
	"docksmith/internal/image"
	"docksmith/internal/layers"
	"docksmith/internal/parser"
	"docksmith/internal/runtime"
)

type BuildOptions struct {
	Tag     string
	Context string
	NoCache bool
	Stdout  io.Writer
}

type Engine struct {
	store *image.Store
	cache *cache.Cache
}

func NewEngine(store *image.Store, c *cache.Cache) *Engine {
	return &Engine{store: store, cache: c}
}

func assembleTempRootFS(store *image.Store, layerList []image.LayerEntry) (string, error) {
	tempDir, err := os.MkdirTemp("", "docksmith-build-*")
	if err != nil {
		return "", err
	}
	for _, l := range layerList {
		tarPath := store.LayerPath(l.Digest)
		if err := layers.ExtractTar(tarPath, tempDir); err != nil {
			os.RemoveAll(tempDir)
			return "", fmt.Errorf("extracting layer %s: %w", l.Digest[:20], err)
		}
	}
	return tempDir, nil
}

func snapshotFilesystem(rootFS string) (map[string]string, error) {
	snapshot := make(map[string]string)
	filepath.WalkDir(rootFS, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		// Skip symlinks to avoid hashing issues
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		rel, _ := filepath.Rel(rootFS, path)
		h, _ := HashFile(path)
		snapshot[rel] = h
		return nil
	})
	return snapshot, nil
}

func (e *Engine) Build(opts BuildOptions) error {
	insts, err := parser.ParseFile(filepath.Join(opts.Context, "Docksmithfile"))
	if err != nil {
		return err
	}

	envState := make(map[string]string)
	var workDir string
	var cmd []string
	var layerList []image.LayerEntry
	var baseManifest *image.Manifest
	var prevLayerDigest string
	var cacheMiss bool

	startTime := time.Now()

	for i, inst := range insts {
		stepNum := i + 1
		total := len(insts)

		switch inst.Type {
		case parser.FROM, parser.WORKDIR, parser.ENV, parser.CMD:
			fmt.Fprintf(opts.Stdout, "Step %d/%d : %s %s\n", stepNum, total, inst.Type, inst.Args)
		}

		switch inst.Type {
		case parser.FROM:
			parsed, err := parser.ParseFROM(inst.Args)
			if err != nil {
				return err
			}
			baseManifest, err = e.store.LoadManifest(parsed.Name, parsed.Tag)
			if err != nil {
				return fmt.Errorf("base image not found: %w", err)
			}
			layerList = append(layerList, baseManifest.Layers...)
			for _, envItem := range baseManifest.Config.Env {
				parts := strings.SplitN(envItem, "=", 2)
				if len(parts) == 2 {
					envState[parts[0]] = parts[1]
				}
			}
			workDir = baseManifest.Config.WorkingDir
			if workDir == "" {
				workDir = "/"
			}
			prevLayerDigest = baseManifest.Digest

		case parser.WORKDIR:
			workDir = inst.Args

		case parser.ENV:
			parsed, _ := parser.ParseENV(inst.Args)
			envState[parsed.Key] = parsed.Value

		case parser.CMD:
			parsed, _ := parser.ParseCMD(inst.Args)
			cmd = parsed

		case parser.COPY:
			stepStart := time.Now()
			fmt.Fprintf(opts.Stdout, "Step %d/%d : %s %s", stepNum, total, inst.Type, inst.Args)
			parsed, err := parser.ParseCOPY(inst.Args)
			if err != nil {
				return err
			}

			sources, _ := GlobFiles(opts.Context, parsed.Src)
			fileHashes := make(map[string]string)
			for _, src := range sources {
				h, _ := HashFile(filepath.Join(opts.Context, src))
				fileHashes[src] = h
			}

			keyInput := cache.CacheKeyInput{
				PrevLayerDigest: prevLayerDigest,
				Instruction:     fmt.Sprintf("COPY %s", inst.Args),
				WorkDir:         workDir,
				EnvState:        envState,
				FileHashes:      fileHashes,
			}
			cacheKey := cache.ComputeKey(keyInput)
			cachedLayer := e.cache.Lookup(cacheKey)

			if cachedLayer != "" && !opts.NoCache && !cacheMiss && e.store.LayerExists(cachedLayer) {
				fi, _ := os.Stat(e.store.LayerPath(cachedLayer))
				layerList = append(layerList, image.LayerEntry{
					Digest:    cachedLayer,
					Size:      fi.Size(),
					CreatedBy: "COPY " + inst.Args,
				})
				prevLayerDigest = cachedLayer
				fmt.Fprintf(opts.Stdout, " [CACHE HIT] %.2fs\n", time.Since(stepStart).Seconds())
				continue
			}

			cacheMiss = true
			tempFS, err := assembleTempRootFS(e.store, layerList)
			if err != nil {
				fmt.Fprintln(opts.Stdout)
				return fmt.Errorf("COPY: assembling rootfs: %w", err)
			}

			// Build the list of tar entries for this COPY layer.
			// The dest path inside the image is always absolute.
			dest := parsed.Dest
			if !filepath.IsAbs(dest) {
				dest = filepath.Join(workDir, dest)
			}

			var entries []TarEntry

			// Always ensure the destination directory itself exists in the layer
			destDir := dest
			if len(sources) == 1 {
				// If dest doesn't end with /, and src is a file, dest is the file path
				srcInfo, _ := os.Stat(filepath.Join(opts.Context, sources[0]))
				if srcInfo != nil && !srcInfo.IsDir() && !strings.HasSuffix(parsed.Dest, "/") {
					destDir = filepath.Dir(dest)
				}
			}

			// Add parent directory entries all the way up
			for d := destDir; d != "/" && d != "."; d = filepath.Dir(d) {
				entries = append(entries, TarEntry{
					ArchivePath: d,
					IsDir:       true,
					Mode:        0755,
				})
			}

			for _, src := range sources {
				srcPath := filepath.Join(opts.Context, src)
				srcInfo, err := os.Stat(srcPath)
				if err != nil {
					continue
				}

				var archPath string
				if srcInfo.IsDir() || strings.HasSuffix(parsed.Dest, "/") {
					archPath = filepath.Join(dest, filepath.Base(src))
				} else {
					archPath = dest
				}

				if srcInfo.IsDir() {
					// Recursively add all files in the directory
					dirEntries, _ := CollectDirEntries(srcPath, archPath)
					entries = append(entries, dirEntries...)
				} else {
					entries = append(entries, TarEntry{
						ArchivePath: archPath,
						HostPath:    srcPath,
						IsDir:       false,
						Mode:        srcInfo.Mode(),
					})
				}
			}

			layerPath := filepath.Join(e.store.LayersDir(), "copy-layer.tar")
			digest, size, err := CreateLayerTar(entries, layerPath)
			if err != nil {
				os.RemoveAll(tempFS)
				fmt.Fprintln(opts.Stdout)
				return fmt.Errorf("COPY: creating layer tar: %w", err)
			}

			finalPath := e.store.LayerPath(digest)
			if err := os.Rename(layerPath, finalPath); err != nil {
				os.RemoveAll(tempFS)
				return err
			}

			layerList = append(layerList, image.LayerEntry{
				Digest:    digest,
				Size:      size,
				CreatedBy: "COPY " + inst.Args,
			})
			prevLayerDigest = digest
			e.cache.Store(cacheKey, digest)
			os.RemoveAll(tempFS)
			fmt.Fprintf(opts.Stdout, " [CACHE MISS] %.2fs\n", time.Since(stepStart).Seconds())

		case parser.RUN:
			stepStart := time.Now()
			fmt.Fprintf(opts.Stdout, "Step %d/%d : %s %s", stepNum, total, inst.Type, inst.Args)

			keyInput := cache.CacheKeyInput{
				PrevLayerDigest: prevLayerDigest,
				Instruction:     fmt.Sprintf("RUN %s", inst.Args),
				WorkDir:         workDir,
				EnvState:        envState,
				FileHashes:      nil,
			}
			cacheKey := cache.ComputeKey(keyInput)
			cachedLayer := e.cache.Lookup(cacheKey)

			if cachedLayer != "" && !opts.NoCache && !cacheMiss && e.store.LayerExists(cachedLayer) {
				fi, _ := os.Stat(e.store.LayerPath(cachedLayer))
				layerList = append(layerList, image.LayerEntry{
					Digest:    cachedLayer,
					Size:      fi.Size(),
					CreatedBy: "RUN " + inst.Args,
				})
				prevLayerDigest = cachedLayer
				fmt.Fprintf(opts.Stdout, " [CACHE HIT] %.2fs\n", time.Since(stepStart).Seconds())
				continue
			}

			cacheMiss = true
			tempFS, err := assembleTempRootFS(e.store, layerList)
			if err != nil {
				fmt.Fprintln(opts.Stdout)
				return fmt.Errorf("RUN: assembling rootfs: %w", err)
			}
			// Ensure workdir exists in the rootfs
			os.MkdirAll(filepath.Join(tempFS, workDir), 0755)

			before, _ := snapshotFilesystem(tempFS)

			envList := make([]string, 0, len(envState))
			for k, v := range envState {
				envList = append(envList, k+"="+v)
			}

			runOpts := runtime.RunOptions{
				RootFS:     tempFS,
				Command:    []string{"/bin/sh", "-c", inst.Args},
				Env:        envList,
				WorkingDir: workDir,
				Stdout:     opts.Stdout,
				Stderr:     os.Stderr,
			}

			exitCode, runErr := runtime.RunIsolated(runOpts)
			if runErr != nil || exitCode != 0 {
				os.RemoveAll(tempFS)
				fmt.Fprintln(opts.Stdout)
				return fmt.Errorf("RUN %q failed (exit %d): %v", inst.Args, exitCode, runErr)
			}

			after, _ := snapshotFilesystem(tempFS)
			var curEntries []TarEntry

			for rel, hAfter := range after {
				hBefore, ok := before[rel]
				if !ok || hBefore != hAfter {
					fullPath := filepath.Join(tempFS, rel)
					fi, statErr := os.Lstat(fullPath)
					if statErr != nil {
						continue
					}
					curEntries = append(curEntries, TarEntry{
						ArchivePath: "/" + rel,
						HostPath:    fullPath,
						IsDir:       fi.IsDir(),
						Mode:        fi.Mode(),
					})
				}
			}

			var digest string
			var size int64
			if len(curEntries) > 0 {
				layerPath := filepath.Join(e.store.LayersDir(), "run-layer.tar")
				digest, size, err = CreateLayerTar(curEntries, layerPath)
				if err != nil {
					os.RemoveAll(tempFS)
					return err
				}
				os.Rename(layerPath, e.store.LayerPath(digest))
			} else {
				// Empty layer tar
				tmp, _ := os.CreateTemp(e.store.LayersDir(), "empty-*.tar")
				hw := sha256.New()
				mw := io.MultiWriter(tmp, hw)
				tw := tar.NewWriter(mw)
				tw.Close()
				digest = fmt.Sprintf("sha256:%x", hw.Sum(nil))
				size = 0
				tmp.Close()
				finalPath := e.store.LayerPath(digest)
				os.Rename(tmp.Name(), finalPath)
			}

			layerList = append(layerList, image.LayerEntry{
				Digest:    digest,
				Size:      size,
				CreatedBy: "RUN " + inst.Args,
			})
			prevLayerDigest = digest
			e.cache.Store(cacheKey, digest)
			os.RemoveAll(tempFS)
			fmt.Fprintf(opts.Stdout, " [CACHE MISS] %.2fs\n", time.Since(stepStart).Seconds())
		}
	}

	var envList []string
	for k, v := range envState {
		envList = append(envList, k+"="+v)
	}
	sort.Strings(envList)

	parts := strings.SplitN(opts.Tag, ":", 2)
	tagName := "latest"
	if len(parts) == 2 {
		tagName = parts[1]
	}

	createdAt := e.store.NowISO()
	if !cacheMiss {
		existing, err := e.store.LoadManifest(parts[0], tagName)
		if err == nil {
			createdAt = existing.Created
		}
	}

	m := &image.Manifest{
		Name:    parts[0],
		Tag:     tagName,
		Created: createdAt,
		Config: image.Config{
			Env:        envList,
			Cmd:        cmd,
			WorkingDir: workDir,
		},
		Layers: layerList,
	}

	if err := e.store.SaveManifest(m); err != nil {
		return err
	}

	shortID := ""
	if len(m.Digest) > 19 {
		shortID = m.Digest[7:19]
	}

	fmt.Fprintf(opts.Stdout, "Successfully built %s %s:%s (%.2fs)\n", shortID, m.Name, m.Tag, time.Since(startTime).Seconds())
	return nil
}
