# Docksmith 🔨

A simplified Docker-like container **build and runtime system** written entirely in **Go**, using only the Go standard library. No external dependencies. No daemon. No Docker runtime needed once set up.

---

## What it does

Docksmith lets you:
- **Build** container images from a `Docksmithfile` (similar to a `Dockerfile`)
- **Cache** build layers intelligently — unchanged steps are instant on rebuild
- **Run** containers in an isolated Linux namespace (chroot + PID/mount namespaces)
- **Import** base images from Docker-exported tars
- **Manage** images (list, remove)

All state is stored locally in `~/.docksmith/`.

---

## Platform Requirements

| Requirement | Detail |
|---|---|
| **OS** | Linux only (uses `CLONE_NEWPID`, `CLONE_NEWNS`, `Chroot`) |
| **Privileges** | `sudo` required for `build` and `run` (namespace isolation) |
| **Go** | 1.22+ (no external packages) |
| **One-time setup** | Docker or Skopeo needed only to download the base image once |

---

## Project Structure

```
docksmith/
├── cmd/docksmith/
│   ├── main.go          # CLI entrypoint (build, images, rmi, run, import)
│   └── import.go        # Docker image tar importer
├── internal/
│   ├── parser/          # Docksmithfile parser
│   ├── image/           # Manifest & layer store (~/.docksmith/)
│   ├── cache/           # Build cache index (content-addressed)
│   ├── layers/          # Tar extraction (used by both builder & runtime)
│   ├── builder/         # Build engine + tar creation
│   └── runtime/         # Container execution (chroot + namespaces)
├── sample-app/
│   ├── Docksmithfile    # Sample build spec using all 6 instructions
│   └── app.py           # Python demo app
├── setup.sh             # One-time setup script
└── go.mod
```

---

## Quick Start

### 1. Build the binary

```bash
git clone <repo>
cd docksmith
CGO_ENABLED=0 go build -o docksmith ./cmd/docksmith/
```

### 2. Import a base image (one-time)

You need Docker installed only for this step to download the base image:

```bash
chmod +x setup.sh
./setup.sh
```

This will:
- Pull `python:3.11-alpine` via `docker save`
- Import it into `~/.docksmith/`
- Print confirmation via `docksmith images`

> After this step, **Docker is no longer needed** — everything runs offline.

### 3. Build the sample app

```bash
sudo ./docksmith build -t myapp:latest sample-app/
```

**First build** (cold cache) — all layer steps show `[CACHE MISS]`:
```
Step 1/8 : FROM python:3.11-alpine
Step 2/8 : WORKDIR /app
Step 3/8 : ENV GREETING=Hello
Step 4/8 : ENV TARGET=World
Step 5/8 : ENV APP_MODE=production
Step 6/8 : COPY app.py /app/app.py [CACHE MISS] 0.73s
Step 7/8 : RUN chmod +x /app/app.py [CACHE MISS] 2.13s
Step 8/8 : CMD ["/usr/local/bin/python", "/app/app.py"]
Successfully built de8ceef33b57 myapp:latest (2.86s)
```

### 4. Rebuild (warm cache — instant)

```bash
sudo ./docksmith build -t myapp:latest sample-app/
```

Unchanged steps are cached:
```
Step 6/8 : COPY app.py /app/app.py [CACHE HIT] 0.00s
Step 7/8 : RUN chmod +x /app/app.py [CACHE HIT] 0.00s
Successfully built myapp:latest (0.00s)
```

### 5. Run the container

```bash
sudo ./docksmith run myapp:latest
```

### 6. Override environment variables at runtime

```bash
sudo ./docksmith run -e GREETING=Howdy -e TARGET=Docksmith myapp:latest
```

---

## CLI Reference

### `build`
```bash
sudo ./docksmith build -t <name:tag> [--no-cache] <context-dir>
```
Builds an image from the `Docksmithfile` in `<context-dir>`.

| Flag | Description |
|---|---|
| `-t name:tag` | Image name and tag (required) |
| `--no-cache` | Disable layer cache, force full rebuild |

### `images`
```bash
./docksmith images
```
Lists all locally stored images:
```
NAME      TAG            ID              CREATED
myapp     latest         a48cf6a43453    2026-04-15T15:27:36Z
python    3.11-alpine    6d3e4f674011    2026-04-03T09:55:14Z
```

### `run`
```bash
sudo ./docksmith run [-e KEY=VALUE] <name:tag> [cmd...]
```
Runs a container from a built image.

| Flag | Description |
|---|---|
| `-e KEY=VALUE` | Override environment variable (repeatable) |
| `[cmd...]` | Override the image's default CMD |

### `rmi`
```bash
sudo ./docksmith rmi <name:tag>
```
Removes an image and all its exclusive layers from `~/.docksmith/`.

### `import`
```bash
./docksmith import base <name:tag> <image.tar>
```
Imports a Docker-exported tar as a base image. Only needed for base images you can't build yourself (e.g. `python:3.11-alpine`).

---

## Docksmithfile Syntax

A `Docksmithfile` supports 6 instructions:

```dockerfile
FROM python:3.11-alpine       # Base image (must be first)
WORKDIR /app                  # Set working directory
ENV GREETING=Hello            # Set environment variable
COPY app.py /app/app.py       # Copy file(s) from build context into image
RUN chmod +x /app/app.py      # Execute a command during build
CMD ["/usr/bin/python3", "/app/app.py"]  # Default command (JSON array)
```

| Instruction | Creates Layer? | Cache Key? |
|---|---|---|
| `FROM` | No | No |
| `WORKDIR` | No | Affects subsequent keys |
| `ENV` | No | Affects subsequent keys |
| `COPY` | Yes | Yes (file hashes) |
| `RUN` | Yes (delta only) | Yes |
| `CMD` | No | No |

---

## How Caching Works

Each `COPY` and `RUN` step gets a **cache key** computed from:
- The previous layer's digest
- The instruction text
- Current `WORKDIR`
- All accumulated `ENV` variables (sorted)
- For `COPY`: SHA-256 hash of each source file

If the key matches a stored layer, the step is skipped instantly with `[CACHE HIT]`.
Once **any** step misses the cache, all subsequent steps are forced to re-run (`[CACHE MISS]`).

### Cache test — edit a file and rebuild:
```bash
echo "# changed" >> sample-app/app.py
sudo ./docksmith build -t myapp:latest sample-app/
# COPY → CACHE MISS (file hash changed)
# RUN  → CACHE MISS (forced by upstream miss)
```

---

## How Container Isolation Works

`docksmith run` and the `RUN` build step both use the same `RunIsolated()` function under the hood:

```
Host OS
└── docksmith process
    └── fork() → child process
        ├── Chroot → temp rootfs (assembled from image layers)
        ├── CLONE_NEWPID → isolated PID namespace
        └── CLONE_NEWNS  → isolated mount namespace
```

Files written inside the container (e.g. `/tmp/container-was-here.txt`) **do not appear on the host** after the container exits.

```bash
sudo ./docksmith run myapp:latest
ls /tmp/container-was-here.txt   # → No such file or directory ✅
```

---

## Full Demo Walkthrough

```bash
# One-time setup
./setup.sh

# 1. Cold build
sudo ./docksmith build -t myapp:latest sample-app/

# 2. Warm rebuild (all cache hits)
sudo ./docksmith build -t myapp:latest sample-app/

# 3. Partial cache (edit source, only COPY+RUN miss)
echo "# changed" >> sample-app/app.py
sudo ./docksmith build -t myapp:latest sample-app/

# 4. List images
./docksmith images

# 5. Run container
sudo ./docksmith run myapp:latest

# 6. Override env vars
sudo ./docksmith run -e GREETING=Howdy -e TARGET=Docksmith myapp:latest

# 7. Verify isolation
sudo ./docksmith run myapp:latest
ls /tmp/container-was-here.txt   # Expected: No such file or directory

# 8. Remove image
sudo ./docksmith rmi myapp:latest
```

---

## State Directory Layout

```
~/.docksmith/
├── images/           # JSON manifests: <name>_<tag>.json
├── layers/           # Content-addressed tars: <sha256hash>.tar
└── cache/
    └── index.json    # Cache key → layer digest map
```

---

## Build Constraints

- ✅ Zero external Go packages — stdlib only
- ✅ No Docker/runc/containerd at runtime
- ✅ No network access during build or run
- ✅ Linux only
- ✅ Single binary: `go build -o docksmith ./cmd/docksmith/`
- ✅ Reproducible builds: same input → same layer digest (sorted tar entries + zeroed timestamps)
