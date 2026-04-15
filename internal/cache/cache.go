package cache

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

type CacheKeyInput struct {
	PrevLayerDigest string
	Instruction     string
	WorkDir         string
	EnvState        map[string]string
	FileHashes      map[string]string // COPY only: relative_path -> sha256
}

func ComputeKey(input CacheKeyInput) string {
	h := sha256.New()
	fmt.Fprintf(h, "prev:%s\n", input.PrevLayerDigest)
	fmt.Fprintf(h, "instruction:%s\n", input.Instruction)
	fmt.Fprintf(h, "workdir:%s\n", input.WorkDir)

	var sortedEnvKeys []string
	for k := range input.EnvState {
		sortedEnvKeys = append(sortedEnvKeys, k)
	}
	sort.Strings(sortedEnvKeys)

	for _, k := range sortedEnvKeys {
		fmt.Fprintf(h, "env:%s=%s\n", k, input.EnvState[k])
	}

	var sortedFilePaths []string
	for p := range input.FileHashes {
		sortedFilePaths = append(sortedFilePaths, p)
	}
	sort.Strings(sortedFilePaths)

	for _, p := range sortedFilePaths {
		fmt.Fprintf(h, "file:%s=%s\n", p, input.FileHashes[p])
	}

	return fmt.Sprintf("sha256:%x", h.Sum(nil))
}

type Index struct {
	Entries map[string]string `json:"entries"`
}

type Cache struct {
	IndexPath string
	Index     Index
}

func NewCache(cacheDir string) (*Cache, error) {
	indexPath := filepath.Join(cacheDir, "index.json")
	var idx Index
	idx.Entries = make(map[string]string)

	data, err := os.ReadFile(indexPath)
	if err == nil {
		json.Unmarshal(data, &idx)
	} else if !os.IsNotExist(err) {
		return nil, err
	}

	if idx.Entries == nil {
		idx.Entries = make(map[string]string)
	}

	return &Cache{
		IndexPath: indexPath,
		Index:     idx,
	}, nil
}

func (c *Cache) Lookup(key string) string {
	return c.Index.Entries[key]
}

func (c *Cache) Store(key, layerDigest string) error {
	c.Index.Entries[key] = layerDigest
	data, err := json.MarshalIndent(c.Index, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(c.IndexPath, data, 0644)
}
