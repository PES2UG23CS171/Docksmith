# Design Document: Docksmith

## Overview

Docksmith is a container build and runtime system implemented in Go using only the standard library. The architecture follows a modular design with clear separation of concerns across seven internal packages and a CLI entry point.

The system operates entirely offline after initial base image import, storing all state in `~/.docksmith/` with three subdirectories:
- `images/`: JSON manifests named `<name>_<tag>.json`
- `layers/`: Content-addressable tar files named `<sha256hash>.tar`
- `cache/`: Build cache index mapping cache keys to layer digests

Key design principles:
- **Immutability**: Layers are never modified after creation
- **Content-addressable storage**: Layers identified by SHA-256 digest
- **Reproducibility**: Sorted tar entries and zeroed timestamps ensure deterministic builds
- **Isolation**: Linux namespaces (PID, mount) and chroot provide process separation
- **No external dependencies**: Only Go standard library packages

## Architecture

### Package Structure

```
docksmith/
├── cmd/docksmith/          # CLI entry point
│   ├── main.go            # Subcommand routing (build, images, rmi, run)
│   └── import.go          # Docker tar import logic
└── internal/
    ├── parser/            # Docksmithfile parsing
    ├── image/             # Manifest and storage management
    ├── cache/             # Build cache with key computation
    ├── layers/            # Tar extraction (breaks import cycle)
    ├── builder/           # Image building
    │   ├── tar.go        # Tar creation, glob, file hashing
    │   └── engine.go     # Build orchestration and caching
    └── runtime/           # Container execution with isolation
```

### Data Flow

**Build Flow:**
1. CLI parses flags and invokes `builder.Engine.Build()`
2. Engine parses Docksmithfile using `parser.ParseFile()`
3. For each instruction:
   - FROM: Load base manifest from `image.Store`
   - WORKDIR/ENV/CMD: Update build state (no layer)
   - COPY/RUN: Compute cache key, check `cache.Cache`, create layer if miss
4. Engine assembles final manifest and saves via `image.Store`

**Run Flow:**
1. CLI loads manifest from `image.Store`
2. Runtime assembles rootfs by extracting layers using `layers.ExtractTar()`
3. Runtime executes command with `syscall.SysProcAttr` isolation
4. Cleanup removes temporary rootfs

**Import Flow:**
1. CLI extracts Docker tar to temp directory
2. Importer parses `manifest.json` and config JSON
3. For each layer: compute SHA-256, copy to `layers/`
4. Create Docksmith manifest and save

### Import Cycle Prevention

The `layers` package exists solely to break the circular dependency between `builder` and `runtime`. Both packages need tar extraction functionality:
- `builder` needs it to assemble rootfs for RUN commands
- `runtime` needs it to assemble rootfs for container execution

By placing `ExtractTar()` in a separate `layers` package, both can import it without creating a cycle.



## Components and Interfaces

### Parser Package (`internal/parser/parser.go`)

**Purpose:** Parse Docksmithfile syntax into structured instructions.

**Types:**
```go
type InstructionType string
const (
    FROM    InstructionType = "FROM"
    COPY    InstructionType = "COPY"
    RUN     InstructionType = "RUN"
    WORKDIR InstructionType = "WORKDIR"
    ENV     InstructionType = "ENV"
    CMD     InstructionType = "CMD"
)

type Instruction struct {
    Type    InstructionType
    Args    string
    LineNum int
}

type ParsedFROM struct {
    Image string
    Tag   string
}

type ParsedCOPY struct {
    Src  string
    Dest string
}

type ParsedENV struct {
    Key   string
    Value string
}
```

**Functions:**
- `ParseFile(path string) ([]Instruction, error)`: Read file line-by-line, skip blanks and comments, split on first space to extract keyword and args. Return error with line number for unrecognized instructions.
- `ParseFROM(args string) (ParsedFROM, error)`: Split on `:`, default tag to "latest"
- `ParseCOPY(args string) (ParsedCOPY, error)`: First field is source, last field is destination
- `ParseENV(args string) (ParsedENV, error)`: Validate and split `KEY=VALUE` format
- `ParseCMD(args string) ([]string, error)`: Parse JSON array format

**Error Handling:** Return descriptive errors with line numbers for syntax issues.

### Image Package (`internal/image/image.go`)

**Purpose:** Manage image manifests and storage operations.

**Types:**
```go
type LayerEntry struct {
    Digest    string `json:"digest"`    // "sha256:<hex>"
    Size      int64  `json:"size"`      // bytes
    CreatedBy string `json:"createdBy"` // instruction text
}

type Config struct {
    Env        []string `json:"Env"`        // ["KEY=value", ...]
    Cmd        []string `json:"Cmd"`        // ["binary", "arg1", ...]
    WorkingDir string   `json:"WorkingDir"` // absolute path
}

type Manifest struct {
    Name    string       `json:"name"`
    Tag     string       `json:"tag"`
    Digest  string       `json:"digest"`  // "sha256:<hex>" of canonical form
    Created string       `json:"created"` // RFC3339 timestamp
    Config  Config       `json:"config"`
    Layers  []LayerEntry `json:"layers"`
}

type Store struct {
    baseDir string // ~/.docksmith/
}
```

**Functions:**
- `NewStore(baseDir string) *Store`: Constructor
- `Init() error`: Create images/, layers/, cache/ directories
- `ImagesDir() string`: Return path to images directory
- `LayersDir() string`: Return path to layers directory
- `CacheDir() string`: Return path to cache directory
- `SaveManifest(m *Manifest) error`: Compute digest, write to `images/<name>_<tag>.json`
- `LoadManifest(name, tag string) (*Manifest, error)`: Read and parse manifest
- `ListManifests() ([]*Manifest, error)`: Read all `.json` files in images directory
- `RemoveManifest(name, tag string) error`: Delete manifest file
- `LayerPath(digest string) string`: Return `layers/<hash>.tar` (strip "sha256:" prefix)
- `LayerExists(digest string) bool`: Check if layer file exists
- `NowISO() string`: Return current UTC time in RFC3339 format

**Manifest Digest Computation:**
1. Set `manifest.Digest = ""`
2. Marshal to JSON
3. Compute SHA-256 of JSON bytes
4. Set `manifest.Digest = "sha256:<hex>"`
5. Write file (digest field reflects hash of canonical form)



### Cache Package (`internal/cache/cache.go`)

**Purpose:** Compute cache keys and manage build cache index.

**Types:**
```go
type CacheKeyInput struct {
    PrevLayerDigest string              // digest of previous layer
    Instruction     string              // full instruction text
    WorkDir         string              // current working directory
    EnvState        map[string]string   // accumulated ENV variables
    FileHashes      map[string]string   // COPY only: path -> "sha256:<hex>"
}

type cacheIndex struct {
    Entries map[string]string `json:"entries"` // cache_key -> layer_digest
}

type Cache struct {
    indexPath string
    index     cacheIndex
}
```

**Functions:**
- `NewCache(cacheDir string) (*Cache, error)`: Load or create `index.json`
- `ComputeKey(input CacheKeyInput) string`: Hash inputs in specific order, return "sha256:<hex>"
- `Lookup(key string) string`: Return layer digest or "" if not found
- `Store(key, layerDigest string) error`: Add entry and persist index

**Cache Key Algorithm:**
```go
h := sha256.New()
fmt.Fprintf(h, "prev:%s\n", input.PrevLayerDigest)
fmt.Fprintf(h, "instruction:%s\n", input.Instruction)
fmt.Fprintf(h, "workdir:%s\n", input.WorkDir)
// Sort ENV keys lexicographically
for _, k := range sortedEnvKeys {
    fmt.Fprintf(h, "env:%s=%s\n", k, input.EnvState[k])
}
// Sort file paths lexicographically (COPY only)
for _, p := range sortedFilePaths {
    fmt.Fprintf(h, "file:%s=%s\n", p, input.FileHashes[p])
}
return fmt.Sprintf("sha256:%x", h.Sum(nil))
```

### Layers Package (`internal/layers/extract.go`)

**Purpose:** Extract tar archives to filesystem (breaks import cycle).

**Functions:**
- `ExtractTar(tarPath, destDir string) error`: Extract tar archive to destination directory

**Algorithm:**
1. Open tar file and iterate entries
2. Strip leading "./" from entry names
3. Validate path: `filepath.Clean(target)` must start with `filepath.Clean(destDir)`
4. Handle entry types: TypeDir (mkdir), TypeSymlink (remove existing, create symlink), TypeReg/TypeRegA (create file)
5. Create parent directories as needed

**Security:** Prevents path traversal by validating cleaned paths.

### Builder Package - Tar Operations (`internal/builder/tar.go`)

**Purpose:** Create reproducible tar archives and perform file operations.

**Types:**
```go
type TarEntry struct {
    ArchivePath string      // path inside tar archive
    HostPath    string      // path on host filesystem (empty for dirs)
    IsDir       bool
    Mode        os.FileMode
}
```

**Functions:**
- `CreateLayerTar(entries []TarEntry, dest string) (digest string, size int64, err error)`: Sort entries, zero timestamps, write tar, compute SHA-256, return "sha256:<hex>" and size
- `HashFile(path string) (string, error)`: Compute SHA-256 of file, return "sha256:<hex>"
- `GlobFiles(base, pattern string) ([]string, error)`: Expand glob pattern relative to base directory, support `**` for recursive matching
- `CollectDirEntries(hostDir, archivePrefix string) ([]TarEntry, error)`: Walk directory tree, return TarEntry for all files and subdirectories

**Reproducibility Requirements:**
1. Sort entries by ArchivePath lexicographically before writing
2. Zero all timestamp fields: ModTime, AccessTime, ChangeTime
3. Use `io.MultiWriter` to compute SHA-256 while writing

**Glob Implementation:**
- `*`: Use `filepath.Glob`
- `**`: Walk directory with `filepath.WalkDir`, match parts manually



### Builder Package - Build Engine (`internal/builder/engine.go`)

**Purpose:** Orchestrate image builds with caching and layer creation.

**Types:**
```go
type BuildOptions struct {
    Tag     string    // "name:tag"
    Context string    // build context directory (absolute path)
    NoCache bool
    Stdout  io.Writer
}

type Engine struct {
    store *image.Store
    cache *cache.Cache
}
```

**Build State:**
```go
type buildState struct {
    baseManifest    *image.Manifest
    layers          []image.LayerEntry
    envState        map[string]string  // accumulated ENV
    workDir         string             // current WORKDIR
    cmd             []string           // CMD value
    prevLayerDigest string             // for cache key computation
    cacheMiss       bool               // once true, all subsequent steps miss
    createdAt       string             // preserved if all cache hits
}
```

**Functions:**
- `NewEngine(store *image.Store, cache *cache.Cache) *Engine`: Constructor
- `Build(opts BuildOptions) error`: Main build orchestration

**Build Algorithm:**

1. Parse Docksmithfile
2. Initialize build state
3. For each instruction:
   - Print step: `"Step N/T : <TYPE> <args>\n"`
   - Execute instruction-specific logic
   - Update build state
4. Build final manifest with sorted ENV
5. Determine creation timestamp (preserve if all cache hits)
6. Save manifest
7. Print success: `"Successfully built <12-char-id> <name>:<tag> (<total>s)\n"`

**Instruction Handlers:**

**FROM:**
- Load base manifest from store (error if not found)
- Copy base layers to build state
- Inherit base config ENV, WorkingDir
- Set `prevLayerDigest = baseManifest.Digest`

**WORKDIR:**
- Update `workDir` in build state
- No layer created

**ENV:**
- Parse KEY=VALUE
- Update `envState` in build state
- No layer created

**CMD:**
- Parse JSON array
- Update `cmd` in build state
- No layer created

**COPY:**
1. Compute cache key with file hashes
2. If cache hit AND `!opts.NoCache` AND `!cacheMiss`:
   - Print `[CACHE HIT]`
   - Reuse layer from cache
   - Continue to next instruction
3. If cache miss:
   - Set `cacheMiss = true`
   - Assemble current rootfs to temp directory
   - Ensure `workDir` exists in rootfs
   - Glob source files from build context
   - Build TarEntry list for delta
   - Create parent directories in tar if needed
   - Call `CreateLayerTar()`
   - Clean up temp rootfs immediately
   - Print `[CACHE MISS] %.2fs`
   - Append layer to build state
   - Store in cache
   - Update `prevLayerDigest`

**RUN:**
1. Compute cache key (no file hashes)
2. If cache hit AND `!opts.NoCache` AND `!cacheMiss`:
   - Print `[CACHE HIT]`
   - Reuse layer from cache
   - Continue to next instruction
3. If cache miss:
   - Set `cacheMiss = true`
   - Assemble current rootfs to temp directory
   - Ensure `workDir` exists in rootfs
   - Take filesystem snapshot BEFORE: walk rootfs, record `path -> sha256` for all files
   - Execute command using `runtime.RunIsolated()` with `/bin/sh -c <args>`
   - If exit code != 0: clean up, return error
   - Take filesystem snapshot AFTER
   - Compute delta: files where hash changed or file is new
   - If delta non-empty: create layer tar from delta entries
   - If delta empty: create empty tar (just close writer immediately)
   - Clean up temp rootfs immediately
   - Print `[CACHE MISS] %.2fs`
   - Append layer to build state
   - Store in cache
   - Update `prevLayerDigest`

**Helper Functions:**
- `assembleTempRootFS(layerList []image.LayerEntry) (string, error)`: Create temp dir, extract all layers in order, return path
- `snapshotFilesystem(rootPath string) (map[string]string, error)`: Walk directory, return `path -> sha256` map
- `computeDelta(before, after map[string]string) []string`: Return paths that changed or are new

**Final Manifest Assembly:**
1. Build `config.Env` from `envState` sorted by key lexicographically
2. Set `config.Cmd` from `cmd`
3. Set `config.WorkingDir` from `workDir`
4. Determine `createdAt`:
   - If `!cacheMiss` AND existing manifest exists: use existing `Created`
   - Otherwise: use `image.NowISO()`
5. Create manifest, compute digest, save



### Runtime Package (`internal/runtime/runtime.go`)

**Purpose:** Execute commands in isolated containers using Linux namespaces.

**Types:**
```go
type RunOptions struct {
    RootFS     string      // path to assembled rootfs
    Command    []string    // command and arguments
    Env        []string    // ["KEY=value", ...]
    WorkingDir string      // working directory inside container
    Stdin      io.Reader
    Stdout     io.Writer
    Stderr     io.Writer
}
```

**Functions:**
- `RunIsolated(opts RunOptions) (exitCode int, err error)`: Execute command with namespace isolation
- `AssembleRootFS(store *image.Store, manifest *image.Manifest) (string, error)`: Create temp rootfs by extracting layers
- `BuildEnvList(imageEnv []string, overrides map[string]string) []string`: Merge image ENV with overrides

**RunIsolated Algorithm:**

1. Resolve command binary:
   - Default PATH: `/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin`
   - Search each PATH directory within rootfs (prepend rootfs to path)
   - Return error if binary not found
2. Create `exec.Cmd` with resolved binary path
3. Set `cmd.SysProcAttr`:
```go
cmd.SysProcAttr = &syscall.SysProcAttr{
    Chroot:       opts.RootFS,
    Cloneflags:   syscall.CLONE_NEWPID | syscall.CLONE_NEWNS,
    Unshareflags: syscall.CLONE_NEWNS,
}
```
4. Set working directory (default to "/" if empty)
5. Set environment variables
6. Connect stdin/stdout/stderr
7. Run command
8. Handle exit:
   - `*exec.ExitError`: return exit code, nil error
   - Other error: return 1, wrapped error

**AssembleRootFS Algorithm:**
1. Create temporary directory
2. For each layer in manifest (in order):
   - Get layer path from store
   - Extract using `layers.ExtractTar()`
3. Return temp directory path (caller must clean up)

**BuildEnvList Algorithm:**
1. Parse image ENV into map
2. Apply overrides (overrides take precedence)
3. Convert back to `["KEY=value", ...]` slice

**Isolation Guarantees:**
- Files written inside container do not appear on host
- Process tree isolated (PID namespace)
- Mount namespace prevents mount pollution
- Chroot restricts filesystem access

### CLI Package (`cmd/docksmith/main.go`)

**Purpose:** Command-line interface and subcommand routing.

**Subcommands:**

**build:**
- Flags: `-t <name:tag>` (required), `--no-cache`
- Args: `<context>` (required)
- Logic:
  1. Parse tag into name and tag parts
  2. Convert context to absolute path
  3. Initialize store and cache
  4. Create engine
  5. Call `engine.Build()` with options

**images:**
- No flags or args
- Logic:
  1. Initialize store
  2. Call `store.ListManifests()`
  3. Format output using `text/tabwriter`:
```
NAME    TAG      ID              CREATED
alpine  3.18     8ca4688f4f35    2024-01-15T10:00:00Z
myapp   latest   a3f9b2c1d4e5    2024-01-15T10:01:00Z
```
  4. ID = first 12 characters of digest after "sha256:" prefix

**rmi:**
- Args: `<name:tag>` (required)
- Logic:
  1. Initialize store
  2. Load manifest to get layer digests
  3. For each layer: remove layer file (warn if missing, don't fail)
  4. Remove manifest file
  5. Print `"Removed <name>:<tag>"`

**run:**
- Flags: `-e KEY=VALUE` (repeatable)
- Args: `<name:tag>` (required), `[cmd...]` (optional)
- Logic:
  1. Parse `-e` flags into override map
  2. Initialize store
  3. Load manifest
  4. Determine command: cmdOverride > manifest.Config.Cmd (error if neither)
  5. Build environment list with overrides
  6. Call `runtime.AssembleRootFS()`
  7. Call `runtime.RunIsolated()`
  8. Clean up rootfs with `os.RemoveAll()`
  9. Exit with container exit code

**import:**
- Args: `base <name:tag> <image.tar>` (required)
- Logic: Delegate to `import.go`

**State Directory:**
- Base directory: `filepath.Join(os.UserHomeDir(), ".docksmith")`
- Create on first use



### Import Package (`cmd/docksmith/import.go`)

**Purpose:** Import Docker tar format images as Docksmith base images.

**Function:**
- `importBase(store *image.Store, nameTag, tarPath string) error`: Import Docker image tar

**Algorithm:**

1. Extract entire image tar to temporary directory
2. Read and parse `manifest.json`:
```json
[{
  "Config": "abc123.json",
  "RepoTags": ["alpine:3.18"],
  "Layers": ["abc/layer.tar"]
}]
```
3. Read config JSON file to extract:
   - `config.Env` (environment variables)
   - `config.Cmd` (default command)
   - `config.WorkingDir` (working directory)
4. For each layer path in `Layers`:
   - Compute SHA-256 of layer tar file bytes
   - Copy to `~/.docksmith/layers/<hash>.tar`
   - Skip if layer already exists
   - Record digest and size in LayerEntry
5. Build Docksmith manifest:
   - Set name and tag from nameTag argument
   - Set created timestamp using `image.NowISO()`
   - Set config from Docker config
   - Set layers from processed layer entries
6. Compute manifest digest
7. Save manifest using `store.SaveManifest()`
8. Clean up temporary directory

**Layer Path Formats:**
- Old Docker format: `<hash>/layer.tar`
- OCI format: `blobs/sha256/<hash>`
- Handle both by checking if path contains "blobs/"

## Data Models

### Manifest JSON Structure

```json
{
  "name": "myapp",
  "tag": "latest",
  "digest": "sha256:a3f9b2c1d4e5...",
  "created": "2024-01-15T10:01:00Z",
  "config": {
    "Env": ["GREETING=Hello", "TARGET=World"],
    "Cmd": ["/usr/bin/python3", "/app/app.py"],
    "WorkingDir": "/app"
  },
  "layers": [
    {
      "digest": "sha256:8ca4688f4f35...",
      "size": 1234567,
      "createdBy": "FROM python:3.11-alpine"
    },
    {
      "digest": "sha256:b2c1d4e5a3f9...",
      "size": 4096,
      "createdBy": "COPY app.py /app/app.py"
    }
  ]
}
```

### Cache Index JSON Structure

```json
{
  "entries": {
    "sha256:abc123...": "sha256:def456...",
    "sha256:789xyz...": "sha256:012uvw..."
  }
}
```

### Docker Manifest JSON Structure (Import)

```json
[
  {
    "Config": "abc123.json",
    "RepoTags": ["alpine:3.18"],
    "Layers": [
      "abc/layer.tar",
      "def/layer.tar"
    ]
  }
]
```

### Docker Config JSON Structure (Import)

```json
{
  "config": {
    "Env": ["PATH=/usr/local/bin:/usr/bin"],
    "Cmd": ["/bin/sh"],
    "WorkingDir": "/"
  }
}
```

### File System Layout

```
~/.docksmith/
├── images/
│   ├── alpine_3.18.json
│   ├── python_3.11-alpine.json
│   └── myapp_latest.json
├── layers/
│   ├── 8ca4688f4f35a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6.tar
│   ├── b2c1d4e5a3f9b8c7d6e5f4a3b2c1d0e9f8a7b6c5d4e3f2a1b0c9d8e7f6a5b4.tar
│   └── ...
└── cache/
    └── index.json
```



## Correctness Properties

A property is a characteristic or behavior that should hold true across all valid executions of a system—essentially, a formal statement about what the system should do. Properties serve as the bridge between human-readable specifications and machine-verifiable correctness guarantees.

### Property 1: Tar Entry Sorting for Reproducibility

*For any* set of tar entries with the same content but different ordering, creating layer tars from these entries should produce identical digests.

**Validates: Requirements 4.1, 10.1**

### Property 2: Timestamp Zeroing for Reproducibility

*For any* layer tar created by the builder, all tar header timestamp fields (ModTime, AccessTime, ChangeTime) should be zero values.

**Validates: Requirements 4.2, 10.2**

### Property 3: Lexicographic Sorting for Cache Keys

*For any* cache key computation with the same environment variables and file hashes but in different orders, the computed cache key should be identical.

**Validates: Requirements 5.2, 5.3, 10.3**

### Property 4: Content-Addressable Layer Storage

*For any* layer tar file stored in the layers directory, the filename (without .tar extension) should match the SHA-256 hash of the file contents.

**Validates: Requirements 3.4**

### Property 5: Manifest Digest Round-Trip

*For any* manifest, computing the digest by setting digest to empty, marshaling to JSON, hashing, and setting the digest field should produce a consistent digest value when repeated.

**Validates: Requirements 3.3**

### Property 6: Parser Instruction Recognition

*For any* Docksmithfile containing only valid instructions (FROM, COPY, RUN, WORKDIR, ENV, CMD), parsing should succeed and return the correct instruction types.

**Validates: Requirements 2.1**

### Property 7: Parser Error with Line Number

*For any* Docksmithfile containing an unrecognized instruction, the parser should return an error message that includes the line number where the error occurred.

**Validates: Requirements 2.2, 11.2**

### Property 8: FROM Tag Defaulting

*For any* FROM instruction without an explicit tag, the parser should default the tag to "latest".

**Validates: Requirements 2.3**

### Property 9: Parser Comment and Blank Line Skipping

*For any* Docksmithfile with comments (lines starting with #) and blank lines, these lines should not appear in the parsed instruction list.

**Validates: Requirements 2.7**

### Property 10: Glob Pattern Expansion

*For any* directory structure and glob pattern (including * and **), the glob expansion should return all matching files relative to the base directory.

**Validates: Requirements 4.4**

### Property 11: File Hash Computation

*For any* file, computing its SHA-256 hash should return a string in "sha256:<hex>" format that matches the actual content hash.

**Validates: Requirements 4.6**

### Property 12: Path Traversal Prevention

*For any* tar archive containing entries with path traversal attempts (e.g., "../../../etc/passwd"), extraction should skip these entries and not create files outside the destination directory.

**Validates: Requirements 4.7, 8.3, 11.6**

### Property 13: Cache Key Determinism

*For any* cache key input with the same values, computing the cache key multiple times should always produce the same result.

**Validates: Requirements 5.1**

### Property 14: Cache Persistence Round-Trip

*For any* cache entry stored in the cache, reloading the cache from disk should preserve the entry.

**Validates: Requirements 5.6**

### Property 15: Cache Lookup Behavior

*For any* cache key, looking up a key that exists should return the layer digest, and looking up a key that doesn't exist should return an empty string.

**Validates: Requirements 5.5**

### Property 16: WORKDIR/ENV/CMD No Layer Creation

*For any* build containing only WORKDIR, ENV, and CMD instructions (after FROM), the number of layers should equal the number of base image layers (no new layers created).

**Validates: Requirements 6.2, 6.3, 6.4**

### Property 17: Cache Miss Propagation

*For any* build where a cache miss occurs at instruction N, all subsequent COPY and RUN instructions should also be cache misses regardless of their cache keys.

**Validates: Requirements 6.7**

### Property 18: RUN Command Failure Handling

*For any* RUN instruction that executes a command with non-zero exit code, the build should fail and return an error.

**Validates: Requirements 6.10, 11.4**

### Property 19: Manifest ENV Sorting

*For any* completed build, the environment variables in the final manifest's config should be sorted lexicographically by key.

**Validates: Requirements 6.11**

### Property 20: Timestamp Preservation on Full Cache Hit

*For any* image that is rebuilt with all cache hits (no cache misses), the new manifest's creation timestamp should match the existing manifest's timestamp.

**Validates: Requirements 6.12**

### Property 21: Binary Resolution in Rootfs

*For any* command execution, the binary should be resolved by searching PATH directories within the rootfs, not on the host filesystem.

**Validates: Requirements 7.2**

### Property 22: Layer Extraction Order

*For any* image manifest, assembling the rootfs should extract layers in the order they appear in the manifest's layers array.

**Validates: Requirements 7.3**

### Property 23: Exit Code Preservation

*For any* command that exits with a specific exit code, the runtime should return that exact exit code (not 1 or 0).

**Validates: Requirements 7.4**

### Property 24: Environment Variable Override Precedence

*For any* image with environment variables and user-provided overrides, the final environment should contain the override values for overlapping keys.

**Validates: Requirements 7.7**

### Property 25: Tar Entry Type Handling

*For any* tar archive containing directories, regular files, and symlinks, extraction should correctly create all three entry types.

**Validates: Requirements 8.1**

### Property 26: Leading Dot-Slash Stripping

*For any* tar archive with entry names starting with "./", extraction should strip the prefix and create files at the correct relative paths.

**Validates: Requirements 8.2**

### Property 27: Parent Directory Creation

*For any* tar archive containing files in nested directories, extraction should create all necessary parent directories.

**Validates: Requirements 8.4**

### Property 28: Docker Manifest Parsing

*For any* valid Docker image tar with manifest.json, the importer should correctly extract the config path, repo tags, and layer paths.

**Validates: Requirements 9.2**

### Property 29: Docker Config Extraction

*For any* Docker config JSON, the importer should correctly extract environment variables, command, and working directory into the Docksmith manifest.

**Validates: Requirements 9.3**

### Property 30: Layer Deduplication on Import

*For any* Docker image imported twice, layers that already exist in the store should not be copied again.

**Validates: Requirements 9.5**

### Property 31: Docker Layer Path Format Compatibility

*For any* Docker tar using either old format (<hash>/layer.tar) or OCI format (blobs/sha256/<hash>), the importer should correctly identify and import layers.

**Validates: Requirements 9.6**

### Property 32: Build Reproducibility

*For any* build context built twice with the same Docksmithfile and source files, all layer digests should be identical.

**Validates: Requirements 10.4**

### Property 33: Cached Build Manifest Reproducibility

*For any* image rebuilt with all cache hits, the new manifest digest should be identical to the existing manifest digest.

**Validates: Requirements 10.5**



## Error Handling

### Parser Errors

**Unrecognized Instructions:**
- Error format: `"line %d: unrecognised instruction \"%s\""`
- Include line number for easy debugging
- Return immediately on first error

**Invalid Syntax:**
- ENV without `=`: Return error describing expected format
- CMD not JSON array: Return JSON parsing error
- COPY with insufficient arguments: Return error describing expected format

### Store Errors

**Manifest Not Found:**
- Error format: `"image %s:%s not found"`
- Clear indication that image doesn't exist
- Suggest using `docksmith images` to list available images

**Directory Creation Failures:**
- Wrap errors with context about which directory failed
- Include underlying OS error

**File I/O Errors:**
- Wrap errors with context about operation (read/write)
- Include file path in error message

### Build Errors

**Base Image Not Found:**
- Error format: `"base image %s:%s not found"`
- Suggest using `docksmith import` to import base images
- Fail build immediately

**COPY Source Not Found:**
- Error format: `"COPY source pattern '%s' matched no files"`
- Include the pattern that failed
- Fail build immediately

**RUN Command Failure:**
- Error format: `"RUN command failed with exit code %d"`
- Include command that failed
- Include any stderr output from command
- Clean up temporary rootfs before returning error

**Glob Expansion Errors:**
- Return error if glob pattern is malformed
- Return error if base directory doesn't exist

### Runtime Errors

**Binary Not Found:**
- Error format: `"command '%s' not found in PATH"`
- Include searched PATH directories
- Return exit code 1

**Rootfs Assembly Failure:**
- Wrap layer extraction errors with layer digest
- Clean up partial rootfs on failure

**Namespace Creation Failure:**
- Include underlying syscall error
- Indicate that root privileges may be required

### Import Errors

**Invalid Docker Tar:**
- Error if manifest.json missing or malformed
- Error if config JSON missing or malformed
- Include specific parsing errors

**Layer Copy Failures:**
- Wrap errors with layer path
- Continue with other layers if one fails (warn only)

### General Error Handling Principles

1. **Context Preservation:** Wrap errors with context about what operation was being performed
2. **Resource Cleanup:** Always clean up temporary directories and files on error paths
3. **Early Return:** Fail fast on unrecoverable errors
4. **Clear Messages:** Error messages should be actionable and include relevant details
5. **No Silent Failures:** All errors should be logged or returned, never silently ignored



## Testing Strategy

### Dual Testing Approach

Docksmith will use both unit tests and property-based tests to ensure comprehensive coverage:

**Unit Tests:** Verify specific examples, edge cases, and error conditions
- Specific Docksmithfile parsing examples
- Error handling for invalid inputs
- Integration between components
- Edge cases like empty directories, single files, symlinks

**Property Tests:** Verify universal properties across all inputs
- Reproducibility properties (sorting, timestamps, cache keys)
- Round-trip properties (serialization, parsing)
- Invariants (content-addressable storage, cache consistency)
- Comprehensive input coverage through randomization

Both approaches are complementary and necessary. Unit tests catch concrete bugs in specific scenarios, while property tests verify general correctness across a wide range of inputs.

### Property-Based Testing Configuration

**Library:** Use `testing/quick` from Go standard library for property-based testing

**Test Configuration:**
- Minimum 100 iterations per property test (due to randomization)
- Each property test must reference its design document property
- Tag format: `// Feature: docksmith, Property N: <property_text>`

**Example Property Test Structure:**
```go
func TestProperty1_TarEntrySorting(t *testing.T) {
    // Feature: docksmith, Property 1: Tar Entry Sorting for Reproducibility
    
    f := func(entries []TarEntry) bool {
        // Shuffle entries
        shuffled := shuffle(entries)
        
        // Create tars from both orderings
        digest1, _, _ := CreateLayerTar(entries, "/tmp/tar1")
        digest2, _, _ := CreateLayerTar(shuffled, "/tmp/tar2")
        
        // Digests should be identical
        return digest1 == digest2
    }
    
    if err := quick.Check(f, &quick.Config{MaxCount: 100}); err != nil {
        t.Error(err)
    }
}
```

### Test Coverage by Component

**Parser Package:**
- Unit tests: Valid instruction parsing, error cases with line numbers
- Property tests: Comment skipping, blank line handling, tag defaulting

**Image Package:**
- Unit tests: Directory creation, file naming conventions
- Property tests: Manifest digest computation, round-trip serialization

**Cache Package:**
- Unit tests: Cache initialization, empty cache behavior
- Property tests: Cache key determinism, sorting independence, persistence

**Layers Package:**
- Unit tests: Specific tar structures, symlink handling
- Property tests: Path traversal prevention, entry type handling

**Builder Package (tar.go):**
- Unit tests: Glob edge cases, empty directories
- Property tests: Reproducibility (sorting, timestamps), hash computation, glob expansion

**Builder Package (engine.go):**
- Unit tests: Specific Docksmithfile builds, error scenarios
- Property tests: Cache miss propagation, layer creation rules, manifest assembly

**Runtime Package:**
- Unit tests: Binary resolution, exit code handling
- Property tests: Layer extraction order, environment merging, exit code preservation

**Import Package:**
- Unit tests: Docker tar format variations
- Property tests: Layer deduplication, format compatibility, config extraction

### Integration Testing

**End-to-End Build Tests:**
- Build sample-app with cold cache (all misses)
- Rebuild with warm cache (all hits)
- Modify source and rebuild (partial cache)
- Verify manifest digests and timestamps

**Import and Run Tests:**
- Import Docker base image
- Build image using imported base
- Run container and verify output
- Verify isolation (files don't leak to host)

### Test Data Generation

**Random Generators for Property Tests:**
- Random Docksmithfiles with valid instructions
- Random directory structures for COPY testing
- Random tar archives with various entry types
- Random environment variable sets
- Random file content for hash testing

**Constraints:**
- Ensure generated data is valid (e.g., valid JSON for CMD)
- Use reasonable sizes (don't generate GB files)
- Include edge cases in generators (empty strings, special characters)

### Continuous Validation

**Build Validation:**
- `go build ./...` must succeed with zero errors
- `go vet ./...` must pass with zero warnings
- All tests must pass: `go test ./...`

**Reproducibility Validation:**
- Build same context twice, verify identical layer digests
- Rebuild with all cache hits, verify identical manifest digest
- Verify tar archives have zero timestamps

### Manual Testing Checklist

1. Build sample-app (cold cache)
2. Rebuild sample-app (warm cache)
3. Modify app.py, rebuild (partial cache)
4. List images
5. Run container
6. Run with environment overrides
7. Verify isolation (check /tmp/container-was-here.txt doesn't exist on host)
8. Remove image
9. Import Docker base image
10. Verify no external dependencies in go.mod

