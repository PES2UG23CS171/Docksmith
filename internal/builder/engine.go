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
		layers.ExtractTar(store.LayerPath(l.Digest), tempDir)
	}
	return tempDir, nil
}

func snapshotFilesystem(rootFS string) (map[string]string, error) {
	snapshot := make(map[string]string)
	filepath.WalkDir(rootFS, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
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
			parsed, _ := parser.ParseCOPY(inst.Args)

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
				fmt.Fprintf(opts.Stdout, "Step %d/%d : %s %s [CACHE HIT] %.2fs\n", stepNum, total, inst.Type, inst.Args, time.Since(stepStart).Seconds())
				fi, _ := os.Stat(e.store.LayerPath(cachedLayer))
				layerList = append(layerList, image.LayerEntry{
					Digest:    cachedLayer,
					Size:      fi.Size(),
					CreatedBy: "COPY " + inst.Args,
				})
				prevLayerDigest = cachedLayer
				continue
			}

			cacheMiss = true
			tempFS, _ := assembleTempRootFS(e.store, layerList)

			destDir := filepath.Join(tempFS, workDir, parsed.Dest)
			os.MkdirAll(filepath.Dir(destDir), 0755)

			var entries []TarEntry
			for _, src := range sources {
				fi, _ := os.Stat(filepath.Join(opts.Context, src))
				archPath := filepath.Join(workDir, parsed.Dest)
				if fi.IsDir() {
					archPath = filepath.Join(workDir, parsed.Dest, filepath.Base(src))
				} else if strings.HasSuffix(parsed.Dest, "/") {
					archPath = filepath.Join(workDir, parsed.Dest, filepath.Base(src))
				}
				entries = append(entries, TarEntry{
					ArchivePath: archPath,
					HostPath:    filepath.Join(opts.Context, src),
					IsDir:       fi.IsDir(),
					Mode:        fi.Mode(),
				})
			}

			digest, size, err := CreateLayerTar(entries, filepath.Join(e.store.LayersDir(), "temp.tar"))
			if err != nil {
				os.RemoveAll(tempFS)
				return err
			}

			os.Rename(filepath.Join(e.store.LayersDir(), "temp.tar"), e.store.LayerPath(digest))

			fmt.Fprintf(opts.Stdout, "Step %d/%d : %s %s [CACHE MISS] %.2fs\n", stepNum, total, inst.Type, inst.Args, time.Since(stepStart).Seconds())

			layerList = append(layerList, image.LayerEntry{
				Digest:    digest,
				Size:      size,
				CreatedBy: "COPY " + inst.Args,
			})
			prevLayerDigest = digest
			e.cache.Store(cacheKey, digest)
			os.RemoveAll(tempFS)

		case parser.RUN:
			stepStart := time.Now()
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
				fmt.Fprintf(opts.Stdout, "Step %d/%d : %s %s [CACHE HIT] %.2fs\n", stepNum, total, inst.Type, inst.Args, time.Since(stepStart).Seconds())
				fi, _ := os.Stat(e.store.LayerPath(cachedLayer))
				layerList = append(layerList, image.LayerEntry{
					Digest:    cachedLayer,
					Size:      fi.Size(),
					CreatedBy: "RUN " + inst.Args,
				})
				prevLayerDigest = cachedLayer
				continue
			}

			cacheMiss = true
			tempFS, _ := assembleTempRootFS(e.store, layerList)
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

			exitCode, err := runtime.RunIsolated(runOpts)
			if err != nil || exitCode != 0 {
				os.RemoveAll(tempFS)
				return fmt.Errorf("command failed with exit code %d: %v", exitCode, err)
			}

			after, _ := snapshotFilesystem(tempFS)
			var curEntries []TarEntry

			for rel, hAfter := range after {
				hBefore, ok := before[rel]
				if !ok || hBefore != hAfter {
					fi, _ := os.Stat(filepath.Join(tempFS, rel))
					curEntries = append(curEntries, TarEntry{
						ArchivePath: "/" + rel,
						HostPath:    filepath.Join(tempFS, rel),
						IsDir:       fi.IsDir(),
						Mode:        fi.Mode(),
					})
				}
			}

			var digest string
			var size int64
			if len(curEntries) > 0 {
				digest, size, _ = CreateLayerTar(curEntries, filepath.Join(e.store.LayersDir(), "temp.tar"))
				os.Rename(filepath.Join(e.store.LayersDir(), "temp.tar"), e.store.LayerPath(digest))
			} else {
				// Empty tar
				tmp, _ := os.CreateTemp(e.store.LayersDir(), "empty-*.tar")
				hw := sha256.New()
				mw := io.MultiWriter(tmp, hw)
				tw := tar.NewWriter(mw)
				tw.Close()
				digest = fmt.Sprintf("sha256:%x", hw.Sum(nil))
				size = 1024 // approx empty tar size
				tmp.Close()
				os.Rename(tmp.Name(), e.store.LayerPath(digest))
			}

			fmt.Fprintf(opts.Stdout, "Step %d/%d : %s %s [CACHE MISS] %.2fs\n", stepNum, total, inst.Type, inst.Args, time.Since(stepStart).Seconds())
			layerList = append(layerList, image.LayerEntry{
				Digest:    digest,
				Size:      size,
				CreatedBy: "RUN " + inst.Args,
			})
			prevLayerDigest = digest
			e.cache.Store(cacheKey, digest)
			os.RemoveAll(tempFS)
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
