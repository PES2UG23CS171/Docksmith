package image

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type LayerEntry struct {
	Digest    string `json:"digest"`
	Size      int64  `json:"size"`
	CreatedBy string `json:"createdBy"`
}

type Config struct {
	Env        []string `json:"Env"`
	Cmd        []string `json:"Cmd"`
	WorkingDir string   `json:"WorkingDir"`
}

type Manifest struct {
	Name    string       `json:"name"`
	Tag     string       `json:"tag"`
	Digest  string       `json:"digest"`
	Created string       `json:"created"`
	Config  Config       `json:"config"`
	Layers  []LayerEntry `json:"layers"`
}

type Store struct {
	rootDir string
}

func NewStore(rootDir string) *Store {
	return &Store{rootDir: rootDir}
}

func (s *Store) ImagesDir() string {
	return filepath.Join(s.rootDir, "images")
}

func (s *Store) LayersDir() string {
	return filepath.Join(s.rootDir, "layers")
}

func (s *Store) CacheDir() string {
	return filepath.Join(s.rootDir, "cache")
}

func (s *Store) Init() error {
	dirs := []string{s.ImagesDir(), s.LayersDir(), s.CacheDir()}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0755); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) SaveManifest(m *Manifest) error {
	m.Digest = ""
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	h := sha256.Sum256(data)
	m.Digest = fmt.Sprintf("sha256:%x", h)

	data, err = json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}

	path := filepath.Join(s.ImagesDir(), fmt.Sprintf("%s_%s.json", m.Name, m.Tag))
	return os.WriteFile(path, data, 0644)
}

func (s *Store) LoadManifest(name, tag string) (*Manifest, error) {
	path := filepath.Join(s.ImagesDir(), fmt.Sprintf("%s_%s.json", name, tag))
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("manifest not found: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *Store) ListManifests() ([]*Manifest, error) {
	entries, err := os.ReadDir(s.ImagesDir())
	if err != nil {
		return nil, err
	}
	var manifests []*Manifest
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.ImagesDir(), e.Name()))
		if err != nil {
			continue
		}
		var m Manifest
		if err := json.Unmarshal(data, &m); err == nil {
			manifests = append(manifests, &m)
		}
	}
	return manifests, nil
}

func (s *Store) RemoveManifest(name, tag string) error {
	path := filepath.Join(s.ImagesDir(), fmt.Sprintf("%s_%s.json", name, tag))
	return os.Remove(path)
}

func (s *Store) LayerPath(digest string) string {
	hex := strings.TrimPrefix(digest, "sha256:")
	return filepath.Join(s.LayersDir(), fmt.Sprintf("%s.tar", hex))
}

func (s *Store) LayerExists(digest string) bool {
	_, err := os.Stat(s.LayerPath(digest))
	return err == nil
}

func (s *Store) NowISO() string {
	return time.Now().UTC().Format(time.RFC3339)
}
