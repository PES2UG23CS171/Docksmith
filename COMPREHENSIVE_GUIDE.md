# DockSmith - Complete Project Guide

## Table of Contents

1. [Project Overview](#project-overview)
2. [Architecture](#architecture)
3. [Installation & Setup](#installation--setup)
4. [Core Components](#core-components)
5. [Commands Reference](#commands-reference)
6. [How It Works](#how-it-works)
7. [Example Usage](#example-usage)
8. [Project Structure](#project-structure)
9. [Technical Details](#technical-details)
10. [Troubleshooting](#troubleshooting)

---

## Project Overview

**DockSmith** is a simplified, lightweight Docker-like container runtime written entirely in Go using only the Go standard library. It allows you to build and run containerized applications similar to Docker but with a minimalist implementation.

### Key Features

- **Simple Container Building**: Build images from Docksmithfiles (similar to Dockerfiles)
- **Image Management**: Store, list, and delete container images
- **Container Execution**: Run isolated containers with environment variables and custom commands
- **Layer Caching**: Build-time caching to speed up image creation
- **Base Image Import**: Import existing Docker images (converted to tar format)
- **Linux-Only**: Designed specifically for Linux systems
- **Pure Go**: No external dependencies beyond Go standard library

### Supported Platforms

- **Linux only** - Required for containerization features (namespace isolation, chroot, etc.)

---

## Architecture

DockSmith follows a modular architecture with clear separation of concerns:

```
┌─────────────────────────────────────────────────────────┐
│                    CLI (main.go)                         │
│  (build, run, images, rmi, import commands)             │
└────────────────────┬────────────────────────────────────┘
                     │
     ┌───────────────┼───────────────┐
     │               │               │
┌────▼────┐    ┌─────▼─────┐    ┌──▼──────┐
│ Builder  │    │  Runtime  │    │  Image  │
│ (Engine) │    │ (Isolated)│    │ (Store) │
└────┬────┘    └─────┬─────┘    └──┬──────┘
     │               │              │
     ├───────┬───────┼──────┬───────┤
     │       │       │      │       │
┌────▼─┐ ┌───▼──┐ ┌──▼──┐ ┌▼──┐ ┌─▼────┐
│Parser│ │Cache │ │Layer│ │TAR│ │ ENV  │
└──────┘ └──────┘ └─────┘ └───┘ └──────┘
```

### Core Layers

1. **CLI Layer** (`cmd/docksmith/main.go`)
   - Command-line interface entry point
   - Handles user commands (build, run, images, etc.)
   - Coordinates with other modules

2. **Builder Engine** (`internal/builder/engine.go`)
   - Parses Docksmithfiles
   - Executes build instructions
   - Manages layer creation and caching

3. **Runtime** (`internal/runtime/runtime.go`)
   - Container execution with namespace isolation
   - Process execution within containers
   - Environment management

4. **Image Store** (`internal/image/image.go`)
   - Manages image metadata (manifests)
   - Stores layer data on disk
   - Tracks image versions and tags

5. **Caching System** (`internal/cache/cache.go`)
   - Build cache indexing
   - Avoids rebuilding unchanged layers

6. **Utilities**
   - **Parser** (`internal/parser/parser.go`): Parses Docksmithfile instructions
   - **Layers** (`internal/layers/extract.go`): TAR extraction and handling
   - **TAR Building** (`internal/builder/tar.go`): Layer tar creation

---

## Installation & Setup

### Prerequisites

- Linux operating system
- Go 1.24.4 or higher
- Docker (for pulling and converting base images)
- `sudo` access (for container building and running)

### Quick Setup

1. **Clone the repository**

   ```bash
   git clone <repository-url>
   cd DockSmith-main
   ```

2. **Run the setup script**

   ```bash
   chmod +x setup.sh
   ./setup.sh
   ```

   This script will:
   - Build the DockSmith CLI binary
   - Check if `python:3.11-alpine` is available
   - Download and import the Python image if needed
   - Display available images

3. **Verify installation**
   ```bash
   ./docksmith images
   ```

### Manual Build (if not using setup.sh)

```bash
go build -o docksmith ./cmd/docksmith/
./docksmith images
```

---

## Core Components

### 1. Image Store (`internal/image/`)

**Purpose**: Manages image metadata and storage

**Key Structures**:

```go
type Manifest struct {
    Name      string       // Image name (e.g., "myapp")
    Tag       string       // Version tag (e.g., "latest")
    Digest    string       // SHA256 hash (e.g., "sha256:abc123...")
    Created   string       // Creation timestamp
    Config    Config       // Runtime configuration
    Layers    []LayerEntry // List of image layers
}

type Config struct {
    Env        []string // Environment variables
    Cmd        []string // Default command to run
    WorkingDir string   // Container working directory
}

type LayerEntry struct {
    Digest    string // Layer SHA256 hash
    Size      int64  // Layer file size in bytes
    CreatedBy string // Command that created this layer
}
```

**Storage Location**: `~/.docksmith/`

- `images/` - Manifest files (JSON)
- `layers/` - Layer data (tar files)
- `cache/` - Build cache index

### 2. Builder Engine (`internal/builder/`)

**Purpose**: Compiles Docksmithfiles into container images

**Build Process**:

1. Parse Docksmithfile
2. Load base image layers
3. For each instruction:
   - Create temporary rootFS from previous layers
   - Execute instruction
   - Create snapshot of filesystem changes
   - Check build cache
   - If not cached: create new layer (tar file)
   - Update cache index
4. Create final manifest with all layers

**Supported Instructions**:

- `FROM <image>:<tag>` - Set base image
- `COPY <src> <dest>` - Copy files from host
- `RUN <command>` - Execute shell command
- `WORKDIR <path>` - Set working directory
- `ENV <key> <value>` - Set environment variable
- `CMD [<cmd>, <arg1>, ...]` - Set default command

### 3. Runtime (`internal/runtime/`)

**Purpose**: Execute containers in isolation

**Isolation Mechanisms**:

- **chroot**: Changes root directory to container filesystem
- **Namespace isolation**: Process and mount namespaces
- **Resource control**: Limited filesystem access

**Execution Flow**:

1. Assemble rootFS (extract all layers)
2. Resolve command (find binary in container)
3. Execute with:
   - Changed root (chroot)
   - Environment variables
   - Working directory
4. Return exit code
5. Cleanup temporary filesystem

### 4. Cache System (`internal/cache/`)

**Purpose**: Speed up builds by reusing layers

**Cache Key Components**:

- Previous layer digest
- Current instruction
- Working directory
- Environment variables
- Input file hashes (for COPY)

**Cache Behavior**:

- If cache hit: reuse existing layer
- If cache miss: execute instruction and save new layer
- Cache can be invalidated with `--no-cache` flag

### 5. Parser (`internal/parser/`)

**Purpose**: Parse Docksmithfile syntax

**Supported Instructions**:

- `FROM` - Base image selection
- `COPY` - File copying
- `RUN` - Command execution
- `WORKDIR` - Directory setting
- `ENV` - Environment variables
- `CMD` - Default command

**Features**:

- Comment support (lines starting with `#`)
- Error reporting with line numbers
- Flexible instruction parsing

### 6. Layer Management (`internal/layers/`)

**Purpose**: Extract and handle tar-based layers

**Operations**:

- Extract layer tars to filesystem
- Handle symlinks and hardlinks
- Validate paths (prevent tar-bomb attacks)
- Support for multiple file types

---

## Commands Reference

### Build Command

Build a container image from a Docksmithfile

**Syntax**:

```bash
sudo ./docksmith build -t <name>:<tag> [--no-cache] <context>
```

**Parameters**:

- `-t <name>:<tag>` (required): Image name and tag
- `--no-cache` (optional): Ignore cache and rebuild all layers
- `<context>` (required): Path to build context directory

**Examples**:

```bash
# Basic build
sudo ./docksmith build -t myapp:latest .

# Build with specific context
sudo ./docksmith build -t myapp:v1.0 ./sample-app

# Ignore cache
sudo ./docksmith build -t myapp:latest --no-cache .
```

**What Happens**:

1. Finds `Docksmithfile` in context directory
2. Parses instructions
3. Loads base image
4. Executes each instruction, creating layers
5. Stores manifest and layers
6. Outputs progress to stdout

---

### Run Command

Execute a container from an image

**Syntax**:

```bash
sudo ./docksmith run [-e KEY=VALUE] <name>:<tag> [command...]
```

**Parameters**:

- `-e KEY=VALUE` (optional): Set environment variables (repeatable)
- `<name>:<tag>` (required): Image name and tag
- `[command...]` (optional): Command to override default CMD

**Examples**:

```bash
# Run with default command
sudo ./docksmith run myapp:latest

# Run with environment override
sudo ./docksmith run -e TARGET=Alice -e GREETING=Hi myapp:latest

# Run with custom command
sudo ./docksmith run myapp:latest /bin/sh

# Multiple environment variables
sudo ./docksmith run -e VAR1=val1 -e VAR2=val2 myapp:latest
```

**What Happens**:

1. Loads image manifest
2. Assembles rootFS from layers
3. Resolves command (uses default CMD if not provided)
4. Executes in isolated container
5. Streams stdout/stderr to terminal
6. Returns container exit code
7. Cleans up temporary filesystem

---

### Images Command

List all stored images

**Syntax**:

```bash
./docksmith images
```

**Output Format**:

```
NAME                TAG        ID              CREATED
python              3.11-alpine sha256:abc123  2024-01-15 10:30:00
myapp               latest     sha256:def456  2024-01-15 11:45:00
```

**Parameters**: None (no sudo needed)

---

### Remove Image Command

Delete an image and its layers

**Syntax**:

```bash
./docksmith rmi <name>:<tag>
```

**Parameters**:

- `<name>:<tag>` (required): Image name and tag (tag defaults to "latest")

**Examples**:

```bash
# Remove specific image
./docksmith rmi myapp:latest

# Remove image (defaults to "latest" tag)
./docksmith rmi myapp
```

**What Happens**:

1. Loads manifest
2. Deletes all associated layers
3. Removes manifest
4. Displays confirmation

---

### Import Base Image Command

Import Docker images converted to tar format

**Syntax**:

```bash
./docksmith import base <name>:<tag> <tar-file>
```

**Parameters**:

- `base` (required): Literal "base" keyword
- `<name>:<tag>` (required): Name and tag for imported image
- `<tar-file>` (required): Path to Docker tar export file

**Preparation** (how to create tar file):

```bash
# On system with Docker installed
docker pull <image>
docker save <image> -o image.tar

# Then transfer image.tar to DockSmith system
# and import it
./docksmith import base myimage:latest image.tar
```

**Example**:

```bash
# Import Python image
./docksmith import base python:3.11-alpine python-3.11-alpine.tar
```

**What Happens**:

1. Extracts Docker tar archive
2. Reads manifest and config
3. Processes each layer
4. Stores layers in `~/.docksmith/layers/`
5. Creates manifest in store
6. Cleans up temporary files

---

## How It Works

### Image Building Workflow

```
┌─────────────────────────────────────────────────────────┐
│ 1. User: sudo docksmith build -t myapp:latest .         │
└────────────────────┬────────────────────────────────────┘
                     │
┌────────────────────▼────────────────────────────────────┐
│ 2. Parse Docksmithfile                                  │
│    Instructions: FROM, COPY, RUN, CMD, ENV, WORKDIR    │
└────────────────────┬────────────────────────────────────┘
                     │
┌────────────────────▼────────────────────────────────────┐
│ 3. Load Base Image (FROM instruction)                   │
│    - Find manifest in ~/.docksmith/images/             │
│    - Get list of layers                                 │
└────────────────────┬────────────────────────────────────┘
                     │
                     │ For each instruction:
┌────────────────────▼────────────────────────────────────┐
│ 4. Create Temporary RootFS                              │
│    - Extract all previous layers to temp directory      │
└────────────────────┬────────────────────────────────────┘
                     │
┌────────────────────▼────────────────────────────────────┐
│ 5. Execute Instruction                                  │
│    - COPY: Copy files into RootFS                      │
│    - RUN: Execute command in temp container            │
│    - ENV: Update environment                           │
│    - WORKDIR: Change working directory                 │
│    - CMD: Store default command                        │
└────────────────────┬────────────────────────────────────┘
                     │
┌────────────────────▼────────────────────────────────────┐
│ 6. Snapshot Filesystem                                  │
│    - Walk entire RootFS                                │
│    - Compute file hashes                               │
│    - Identify changes since previous layer             │
└────────────────────┬────────────────────────────────────┘
                     │
┌────────────────────▼────────────────────────────────────┐
│ 7. Check Build Cache                                    │
│    - Compute cache key from:                           │
│      * Previous layer digest                           │
│      * Current instruction                             │
│      * Working directory                               │
│      * Environment variables                           │
│      * Input file hashes                               │
│    - Look up in cache.index.json                       │
└────────────────────┬────────────────────────────────────┘
                     │
        ┌────────────┴────────────┐
        │                         │
   CACHE HIT                  CACHE MISS
        │                         │
┌───────▼──────┐           ┌──────▼──────┐
│ Reuse Layer  │           │ Create TAR   │
│ (Skip)       │           │ 1. Tar files │
└───────┬──────┘           │ 2. Hash tar  │
        │                  │ 3. Store tar │
        │                  │ 4. Update    │
        │                  │    cache idx │
        │                  └──────┬───────┘
        │                         │
        └────────────┬────────────┘
                     │
┌────────────────────▼────────────────────────────────────┐
│ 8. Repeat for each instruction                          │
└────────────────────┬────────────────────────────────────┘
                     │
┌────────────────────▼────────────────────────────────────┐
│ 9. Create Final Manifest                                │
│    - Combine all layers                                │
│    - Store configuration (CMD, ENV, WORKDIR)          │
│    - Save manifest to ~/.docksmith/images/name_tag.json│
└────────────────────┬────────────────────────────────────┘
                     │
┌────────────────────▼────────────────────────────────────┐
│ 10. Complete                                            │
│     Image ready to run!                                 │
└─────────────────────────────────────────────────────────┘
```

### Container Execution Workflow

```
┌─────────────────────────────────────────────────────────┐
│ 1. User: sudo docksmith run myapp:latest               │
└────────────────────┬────────────────────────────────────┘
                     │
┌────────────────────▼────────────────────────────────────┐
│ 2. Load Image Manifest                                  │
│    - Read from ~/.docksmith/images/myapp_latest.json   │
│    - Get layers and configuration                      │
└────────────────────┬────────────────────────────────────┘
                     │
┌────────────────────▼────────────────────────────────────┐
│ 3. Assemble RootFS                                      │
│    - Create temp directory                              │
│    - Extract all layers in order                        │
│    - Result: complete filesystem tree                   │
└────────────────────┬────────────────────────────────────┘
                     │
┌────────────────────▼────────────────────────────────────┐
│ 4. Prepare Execution                                    │
│    - Determine command to run                          │
│    - Use CMD from image if not specified               │
│    - Resolve command path in container                 │
│    - Search in: /usr/local/sbin, /usr/sbin, /bin, etc │
└────────────────────┬────────────────────────────────────┘
                     │
┌────────────────────▼────────────────────────────────────┐
│ 5. Setup Container Isolation                            │
│    - Fork child process                                │
│    - Set up namespaces (IPC, PID)                      │
│    - Mount new /proc filesystem                        │
└────────────────────┬────────────────────────────────────┘
                     │
┌────────────────────▼────────────────────────────────────┐
│ 6. Apply chroot                                         │
│    - Change root to RootFS                              │
│    - Container now sees only its own filesystem        │
└────────────────────┬────────────────────────────────────┘
                     │
┌────────────────────▼────────────────────────────────────┐
│ 7. Execute Command                                      │
│    - Set environment variables                          │
│    - Set working directory                              │
│    - Execute binary (execve)                           │
│    - Connect stdin/stdout/stderr                        │
└────────────────────┬────────────────────────────────────┘
                     │
┌────────────────────▼────────────────────────────────────┐
│ 8. Wait for Completion                                  │
│    - Container process runs                             │
│    - Output streamed to terminal                        │
│    - Capture exit code                                 │
└────────────────────┬────────────────────────────────────┘
                     │
┌────────────────────▼────────────────────────────────────┐
│ 9. Cleanup                                              │
│    - Remove temporary RootFS                            │
│    - Terminate any remaining processes                 │
│    - Return exit code                                   │
└─────────────────────────────────────────────────────────┘
```

---

## Example Usage

### Complete Example: Building and Running a Python App

#### 1. Create Application Files

**Docksmithfile** (in sample-app/):

```dockerfile
FROM python:3.11-alpine
WORKDIR /app
ENV GREETING=Hello
ENV TARGET=World
ENV APP_MODE=production
COPY app.py /app/app.py
RUN chmod +x /app/app.py
CMD ["/usr/local/bin/python", "/app/app.py"]
```

**app.py** (in sample-app/):

```python
#!/usr/bin/env python3
import os, datetime

print("=" * 50)
print("  Docksmith Demo App")
print("=" * 50)

greeting = os.environ.get("GREETING", "Hello")
target   = os.environ.get("TARGET", "World")
mode     = os.environ.get("APP_MODE", "production")

print(f"\n[ENV] GREETING  = {greeting}")
print(f"[ENV] TARGET    = {target}")
print(f"[ENV] APP_MODE  = {mode}")
print(f"\n{greeting}, {target}! Running in {mode} mode.")
print(f"\n[WORKDIR] {os.getcwd()}")

with open("/tmp/container-was-here.txt", "w") as f:
    f.write(f"Written at {datetime.datetime.now().isoformat()}\n")
print("\n[ISOLATION] Wrote /tmp/container-was-here.txt")
print("[ISOLATION] This file must NOT exist on the host after container exits.")
print("\n" + "=" * 50)
print("  Done!")
print("=" * 50)
```

#### 2. Build the Image

```bash
cd sample-app
sudo ../docksmith build -t myapp:latest .
```

**Output**:

```
Building image myapp:latest from ./Docksmithfile
Processing layer 0: FROM python:3.11-alpine
  Using cached base image...
Processing layer 1: WORKDIR /app
Processing layer 2: ENV GREETING=Hello
Processing layer 3: ENV TARGET=World
Processing layer 4: ENV APP_MODE=production
Processing layer 5: COPY app.py /app/app.py
Processing layer 6: RUN chmod +x /app/app.py
Processing layer 7: CMD ["/usr/local/bin/python", "/app/app.py"]
Build complete: myapp:latest
```

#### 3. List Images

```bash
./docksmith images
```

**Output**:

```
NAME                TAG        ID              CREATED
python              3.11-alpine sha256:abc123  2024-01-15 10:30:00
myapp               latest     sha256:def456  2024-01-15 11:45:00
```

#### 4. Run the Container

**Run with defaults**:

```bash
sudo ../docksmith run myapp:latest
```

**Output**:

```
==================================================
  Docksmith Demo App
==================================================

[ENV] GREETING  = Hello
[ENV] TARGET    = World
[ENV] APP_MODE  = production

Hello, World! Running in production mode.

[WORKDIR] /app

[ISOLATION] Wrote /tmp/container-was-here.txt
[ISOLATION] This file must NOT exist on the host after container exits.

==================================================
  Done!
==================================================
```

**Run with environment overrides**:

```bash
sudo ../docksmith run -e TARGET=Alice -e GREETING=Hi myapp:latest
```

**Output**:

```
[ENV] GREETING  = Hi
[ENV] TARGET    = Alice
[ENV] APP_MODE  = production

Hi, Alice! Running in production mode.
...
```

#### 5. Verify Isolation

```bash
# Check on host (file should NOT exist)
ls /tmp/container-was-here.txt
# Result: file not found (container isolation works!)

# Files created in container are isolated
```

#### 6. Clean Up

```bash
# Remove the image
./docksmith rmi myapp:latest

# Verify it's gone
./docksmith images
```

---

## Project Structure

```
DockSmith-main/
├── README.md                          # Brief overview
├── COMPREHENSIVE_GUIDE.md             # This file
├── go.mod                             # Go module definition
├── setup.sh                           # Automated setup script
│
├── cmd/
│   └── docksmith/
│       ├── main.go                    # CLI entry point & command handlers
│       └── import.go                  # Docker image import logic
│
├── internal/
│   ├── builder/
│   │   ├── engine.go                  # Build orchestration
│   │   ├── tar.go                     # TAR layer creation
│   │   └── Docksmithfile parsing      # Part of engine.go
│   │
│   ├── cache/
│   │   └── cache.go                   # Build cache management
│   │
│   ├── image/
│   │   └── image.go                   # Image storage & metadata
│   │
│   ├── layers/
│   │   └── extract.go                 # TAR extraction utilities
│   │
│   ├── parser/
│   │   └── parser.go                  # Docksmithfile parsing
│   │
│   └── runtime/
│       └── runtime.go                 # Container execution
│
└── sample-app/
    ├── Docksmithfile                  # Example Docksmithfile
    └── app.py                         # Example Python application
```

### Key File Descriptions

| File                          | Purpose             | Key Functions                               |
| ----------------------------- | ------------------- | ------------------------------------------- |
| `cmd/docksmith/main.go`       | CLI entry point     | `main()`, command routing                   |
| `cmd/docksmith/import.go`     | Image importing     | `importBase()`                              |
| `internal/builder/engine.go`  | Build orchestration | `Build()`, layer execution                  |
| `internal/builder/tar.go`     | Layer creation      | `CreateLayerTar()`                          |
| `internal/cache/cache.go`     | Build caching       | `ComputeKey()`, `Lookup()`, `Store()`       |
| `internal/image/image.go`     | Image storage       | `Store`, `LoadManifest()`, `SaveManifest()` |
| `internal/layers/extract.go`  | TAR handling        | `ExtractTar()`                              |
| `internal/parser/parser.go`   | Instruction parsing | `ParseFile()`, `ParseFROM()`, etc.          |
| `internal/runtime/runtime.go` | Container execution | `RunIsolated()`, `AssembleRootFS()`         |

---

## Technical Details

### Storage Layout

```
~/.docksmith/
├── cache/
│   └── index.json                     # Build cache index
│       {
│         "entries": {
│           "sha256:cache_key_1": "sha256:layer_digest_1",
│           "sha256:cache_key_2": "sha256:layer_digest_2"
│         }
│       }
│
├── images/
│   ├── python_3.11-alpine.json        # Manifest for python image
│   └── myapp_latest.json              # Manifest for myapp
│       {
│         "name": "myapp",
│         "tag": "latest",
│         "digest": "sha256:def456...",
│         "created": "2024-01-15T11:45:00Z",
│         "config": {
│           "Env": ["GREETING=Hello", "TARGET=World"],
│           "Cmd": ["/usr/local/bin/python", "/app/app.py"],
│           "WorkingDir": "/app"
│         },
│         "layers": [
│           {
│             "digest": "sha256:base_layer_1",
│             "size": 5242880,
│             "createdBy": "FROM python:3.11-alpine"
│           },
│           ...
│         ]
│       }
│
└── layers/
    ├── sha256_base_layer_1.tar        # Layer 1 (base)
    ├── sha256_layer_2.tar             # Layer 2 (COPY)
    ├── sha256_layer_3.tar             # Layer 3 (RUN)
    └── ...
```

### Cache Key Computation

Build cache keys are deterministic SHA256 hashes computed from:

```
sha256(
  "prev:" + previous_layer_digest
  "instruction:" + instruction_type_and_args
  "workdir:" + current_working_directory
  "env:" + sorted_environment_variables
  "file:" + sorted_file_hashes_with_paths  // for COPY only
)
```

This ensures:

- Same instruction produces same cache key
- Changes in environment invalidate cache
- Changes in copied files invalidate cache
- Different working directory invalidates cache

### Namespace Isolation

DockSmith uses Linux namespaces for isolation:

1. **PID Namespace**: Container processes are isolated from host
2. **IPC Namespace**: Inter-process communication is isolated
3. **Mount Namespace**: Separate /proc filesystem

Combined with **chroot**, this provides file system isolation while keeping the implementation simple.

### Symlink Handling

DockSmith intelligently converts Docker's absolute symlinks to relative symlinks for compatibility with chroot:

```
Example:
  Docker symlink: /bin -> /usr/bin
  Converted to: ../usr/bin (if in same parent)
  or relative path calculation
```

This allows containers to function properly within the chroot environment.

---

## Troubleshooting

### Problem: "Error initializing store: Permission denied"

**Cause**: Cannot write to `~/.docksmith/` directory

**Solution**:

```bash
# Ensure directory exists with correct permissions
mkdir -p ~/.docksmith
chmod 755 ~/.docksmith
```

### Problem: "linux only" error

**Cause**: Attempting to run on non-Linux system

**Solution**: DockSmith requires Linux. Cannot run on macOS or Windows.

### Problem: Build fails with "unrecognised instruction"

**Cause**: Typo or unsupported instruction in Docksmithfile

**Supported instructions**:

- `FROM`
- `COPY`
- `RUN`
- `WORKDIR`
- `ENV`
- `CMD`

### Problem: "sudo: docksmith: command not found"

**Cause**: Docksmith binary not in PATH

**Solution**:

```bash
# Use with full path
sudo ./docksmith build -t myapp:latest .

# Or add to PATH
export PATH=$PATH:$(pwd)
sudo docksmith build -t myapp:latest .
```

### Problem: Container files visible on host after execution

**Cause**: Filesystem isolation issue or running without proper setup

**Solution**: Ensure you're using `sudo` and filesystem isolation is working:

```bash
# Correct usage
sudo ./docksmith run myapp:latest
```

### Problem: Image import fails

**Cause**: Invalid Docker tar format

**Solution**: Ensure the tar file was created correctly:

```bash
# Correct way to create Docker tar
docker save image_name -o image.tar

# Verify tar contents
tar -tzf image.tar | head
# Should show: manifest.json, config files, layers
```

### Problem: Build takes very long on first run

**Cause**: Base image extraction on first build

**Solution**: Normal for first build. Subsequent builds benefit from layer caching.

### Problem: "no command prescribed by image or command line"

**Cause**: Image has no CMD instruction and you didn't provide a command

**Solution**:

```bash
# Provide a command
sudo ./docksmith run myimage:latest /bin/sh

# Or add CMD to Docksmithfile
echo "CMD [\"python\", \"-m\", \"http.server\"]" >> Docksmithfile
```

---

## Summary

DockSmith is a minimal but functional container runtime demonstrating:

- **Image Building**: Parses Docksmithfiles and creates layered images
- **Layer Caching**: Intelligent build caching for fast rebuilds
- **Isolation**: Linux namespaces and chroot for container isolation
- **Simplicity**: Pure Go stdlib, no external dependencies
- **Storage**: File-based image and layer storage
- **Flexibility**: Environment variable overrides and custom commands

It serves as both a practical tool for containerization on Linux and an educational example of how container runtimes work internally.

---

## Quick Reference

### Common Commands

```bash
# Setup
./setup.sh

# Build
sudo ./docksmith build -t myapp:latest ./sample-app

# List images
./docksmith images

# Run
sudo ./docksmith run myapp:latest

# Run with environment variables
sudo ./docksmith run -e KEY=VALUE myapp:latest

# Remove image
./docksmith rmi myapp:latest

# Import Docker image
./docksmith import base python:3.11-alpine python-3.11-alpine.tar
```

### Key Concepts

- **Image**: Template for containers (manifests + layers)
- **Layer**: Snapshot of filesystem changes (tar file)
- **Manifest**: Metadata describing image (name, tag, layers, config)
- **RootFS**: Complete filesystem tree (all layers extracted)
- **Container**: Running instance of an image
- **Cache**: Index of built layers for reuse

---

**Last Updated**: April 2024
