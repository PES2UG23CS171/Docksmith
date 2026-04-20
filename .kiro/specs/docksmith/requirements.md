# Requirements Document: Docksmith

## Introduction

Docksmith is a simplified Docker-like container build and runtime system written entirely in Go using only the standard library. It provides a CLI tool for building container images from Docksmithfiles, managing images, and running isolated containers using Linux namespaces. The system implements layer-based image storage with content-addressable layers, build caching, and reproducible builds without any external dependencies.

## Glossary

- **Docksmith**: The container build and runtime system
- **Docksmithfile**: A text file containing build instructions (similar to Dockerfile)
- **Layer**: A tar archive containing filesystem changes, stored as a content-addressable file
- **Manifest**: A JSON file describing an image, including its layers, configuration, and metadata
- **Cache_Key**: A SHA-256 hash computed from build context to enable layer reuse
- **Rootfs**: The root filesystem assembled from layers for container execution
- **Isolation**: Process separation using Linux namespaces (PID, mount) and chroot
- **Store**: The state directory at ~/.docksmith/ containing images, layers, and cache
- **Base_Image**: A pre-existing image used as the starting point for a build (FROM instruction)
- **Build_Context**: The directory containing source files referenced during image build
- **Content_Addressable**: Storage where files are named by their SHA-256 hash
- **Delta_Tar**: A tar archive containing only files that changed during a build step

## Requirements

### Requirement 1: CLI Interface

**User Story:** As a developer, I want a command-line interface with multiple subcommands, so that I can build images, manage them, and run containers.

#### Acceptance Criteria

1. THE Docksmith SHALL provide a `build` subcommand that accepts `-t <name:tag>` flag, `--no-cache` flag, and a positional context directory argument
2. THE Docksmith SHALL provide an `images` subcommand that lists all stored images with their name, tag, ID, and creation timestamp
3. THE Docksmith SHALL provide an `rmi <name:tag>` subcommand that removes an image and its associated layers
4. THE Docksmith SHALL provide a `run` subcommand that accepts `-e KEY=VALUE` flags (repeatable), an image name:tag, and optional command arguments
5. THE Docksmith SHALL provide an `import base <name:tag> <image.tar>` subcommand that imports Docker tar format images
6. THE Docksmith SHALL compile to a single binary with no external dependencies
7. THE Docksmith SHALL store all state in the `~/.docksmith/` directory

### Requirement 2: Docksmithfile Parser

**User Story:** As a developer, I want to write build instructions in a Docksmithfile, so that I can define how my container image should be constructed.

#### Acceptance Criteria

1. WHEN parsing a Docksmithfile, THE Parser SHALL recognize FROM, COPY, RUN, WORKDIR, ENV, and CMD instructions
2. WHEN encountering an unrecognized instruction, THE Parser SHALL return an error with the line number
3. WHEN parsing a FROM instruction, THE Parser SHALL extract the image name and tag, defaulting tag to "latest"
4. WHEN parsing a COPY instruction, THE Parser SHALL extract source and destination paths
5. WHEN parsing an ENV instruction, THE Parser SHALL validate KEY=VALUE format
6. WHEN parsing a CMD instruction, THE Parser SHALL validate JSON array format
7. THE Parser SHALL skip blank lines and lines starting with `#` (comments)

### Requirement 3: Image Storage and Manifest Management

**User Story:** As a developer, I want images stored with their metadata and layers, so that I can reuse and manage built images.

#### Acceptance Criteria

1. THE Store SHALL organize state into three directories: images/, layers/, and cache/
2. WHEN saving a manifest, THE Store SHALL write it to `images/<name>_<tag>.json`
3. WHEN computing a manifest digest, THE Store SHALL set digest to empty string, marshal to JSON, compute SHA-256, then set digest field to "sha256:<hex>"
4. THE Store SHALL store layers as `layers/<hash>.tar` files where hash is the SHA-256 of the tar contents
5. WHEN loading a manifest, THE Store SHALL return a clear error if the manifest file does not exist
6. THE Store SHALL provide methods to list all manifests, check layer existence, and remove manifests
7. THE Store SHALL create all required directories during initialization

### Requirement 4: Layer Creation and Tar Operations

**User Story:** As a developer, I want filesystem changes captured as reproducible tar archives, so that builds are deterministic and cacheable.

#### Acceptance Criteria

1. WHEN creating a layer tar, THE Builder SHALL sort all tar entries lexicographically by archive path
2. WHEN creating a layer tar, THE Builder SHALL set all timestamp fields (ModTime, AccessTime, ChangeTime) to zero
3. WHEN creating a layer tar, THE Builder SHALL compute SHA-256 digest while writing and return "sha256:<hex>" format
4. THE Builder SHALL support glob patterns including `*` and `**` (recursive) for COPY source paths
5. WHEN collecting directory entries, THE Builder SHALL walk the directory tree and create TarEntry records for all files and subdirectories
6. THE Builder SHALL compute SHA-256 file hashes in "sha256:<hex>" format
7. WHEN extracting a tar, THE Extractor SHALL prevent path traversal attacks by validating cleaned paths

### Requirement 5: Build Caching System

**User Story:** As a developer, I want build steps cached based on their inputs, so that rebuilds are fast when nothing changes.

#### Acceptance Criteria

1. WHEN computing a cache key, THE Cache SHALL hash previous layer digest, instruction text, working directory, environment state, and file hashes in a specific order
2. WHEN computing a cache key, THE Cache SHALL sort environment variables lexicographically by key
3. WHEN computing a cache key for COPY instructions, THE Cache SHALL include SHA-256 hashes of all source files sorted by path
4. THE Cache SHALL store cache entries as a JSON index mapping cache keys to layer digests
5. WHEN looking up a cache key, THE Cache SHALL return the layer digest if found, or empty string if not found
6. WHEN storing a cache entry, THE Cache SHALL persist the updated index to disk
7. THE Cache SHALL load existing cache index on initialization or create a new one if not present

### Requirement 6: Build Engine

**User Story:** As a developer, I want to build container images from Docksmithfiles, so that I can package my applications.

#### Acceptance Criteria

1. WHEN executing a FROM instruction, THE Engine SHALL load the base manifest, inherit its layers and configuration, and set the previous layer digest
2. WHEN executing a WORKDIR instruction, THE Engine SHALL update the working directory state without creating a layer
3. WHEN executing an ENV instruction, THE Engine SHALL update the environment state without creating a layer
4. WHEN executing a CMD instruction, THE Engine SHALL update the command state without creating a layer
5. WHEN executing a COPY instruction, THE Engine SHALL compute a cache key including file hashes, check cache, and either reuse or create a new layer
6. WHEN executing a RUN instruction, THE Engine SHALL compute a cache key, check cache, and either reuse or create a new layer from filesystem delta
7. WHEN a cache miss occurs, THE Engine SHALL set a cache miss flag causing all subsequent steps to also be cache misses
8. WHEN executing a COPY instruction with cache miss, THE Engine SHALL assemble the current rootfs, ensure working directory exists, glob source files, create a delta tar, and update cache
9. WHEN executing a RUN instruction with cache miss, THE Engine SHALL assemble rootfs, take before/after filesystem snapshots, compute delta, create layer tar, and update cache
10. WHEN a RUN command exits with non-zero status, THE Engine SHALL clean up and return an error
11. WHEN all instructions complete, THE Engine SHALL build the final manifest with sorted environment variables and computed digest
12. WHEN all build steps are cache hits, THE Engine SHALL preserve the existing manifest's creation timestamp
13. WHEN any build step is a cache miss, THE Engine SHALL use the current timestamp for the manifest
14. THE Engine SHALL print step progress in the format "Step N/T : <instruction> <args>"
15. THE Engine SHALL print cache status "[CACHE HIT]" or "[CACHE MISS]" with timing for COPY and RUN instructions
16. THE Engine SHALL print final success message with 12-character digest prefix, image name:tag, and total build time

### Requirement 7: Container Runtime

**User Story:** As a developer, I want to run containers with process isolation, so that containerized applications are separated from the host system.

#### Acceptance Criteria

1. WHEN running a container, THE Runtime SHALL use Linux namespaces (CLONE_NEWPID, CLONE_NEWNS) and chroot for isolation
2. WHEN resolving a command binary, THE Runtime SHALL search PATH directories within the rootfs, not on the host
3. WHEN assembling a rootfs, THE Runtime SHALL extract all image layers in order into a temporary directory
4. WHEN a command exits, THE Runtime SHALL return the actual exit code for ExitError, or 1 for other errors
5. THE Runtime SHALL default working directory to "/" if not specified
6. THE Runtime SHALL default PATH to "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
7. THE Runtime SHALL merge image environment variables with user-provided overrides, with overrides taking precedence
8. WHEN a file is written inside a container, THE Runtime SHALL ensure it does not appear on the host filesystem after container exit

### Requirement 8: Layer Extraction

**User Story:** As a developer, I want layers extracted safely into rootfs directories, so that images can be assembled for execution.

#### Acceptance Criteria

1. WHEN extracting a tar, THE Extractor SHALL handle directory, regular file, and symlink entry types
2. WHEN extracting a tar, THE Extractor SHALL strip leading "./" from entry names
3. WHEN extracting a tar, THE Extractor SHALL prevent path traversal by validating that cleaned target paths start with cleaned destination directory
4. WHEN extracting a tar, THE Extractor SHALL create parent directories as needed
5. WHEN extracting a symlink, THE Extractor SHALL remove any existing file before creating the symlink

### Requirement 9: Docker Image Import

**User Story:** As a developer, I want to import Docker tar format images, so that I can use existing base images without rebuilding them.

#### Acceptance Criteria

1. WHEN importing a Docker tar, THE Importer SHALL extract the tar to a temporary directory
2. WHEN importing a Docker tar, THE Importer SHALL parse the manifest.json file to get config path, repo tags, and layer paths
3. WHEN importing a Docker tar, THE Importer SHALL read the config JSON to extract environment variables, command, and working directory
4. WHEN importing a Docker tar, THE Importer SHALL compute SHA-256 of each layer tar file and copy to the layers directory
5. WHEN importing a Docker tar, THE Importer SHALL skip copying layers that already exist in the store
6. WHEN importing a Docker tar, THE Importer SHALL handle both old format (<hash>/layer.tar) and OCI format (blobs/sha256/<hash>) layer paths
7. WHEN importing a Docker tar, THE Importer SHALL create a Docksmith manifest with current timestamp, compute its digest, and save it

### Requirement 10: Reproducible Builds

**User Story:** As a developer, I want builds to be reproducible, so that the same inputs always produce the same layer digests.

#### Acceptance Criteria

1. WHEN creating any tar archive, THE Builder SHALL sort entries lexicographically before writing
2. WHEN creating any tar archive, THE Builder SHALL zero all timestamp fields in tar headers
3. WHEN computing cache keys, THE Builder SHALL sort environment variables and file paths lexicographically
4. THE Builder SHALL ensure that identical build contexts produce identical layer digests
5. THE Builder SHALL ensure that identical cached builds produce identical manifest digests

### Requirement 11: Error Handling and Validation

**User Story:** As a developer, I want clear error messages when operations fail, so that I can diagnose and fix problems.

#### Acceptance Criteria

1. WHEN a base image is not found during FROM, THE Engine SHALL return a clear error message
2. WHEN a Docksmithfile contains invalid syntax, THE Parser SHALL return an error with the line number
3. WHEN a COPY source pattern matches no files, THE Engine SHALL return an error
4. WHEN a RUN command fails, THE Engine SHALL return an error with the exit code
5. WHEN a manifest file is not found, THE Store SHALL return a clear error indicating the image does not exist
6. WHEN path traversal is detected during tar extraction, THE Extractor SHALL skip the entry
7. WHEN a command binary cannot be found in the rootfs, THE Runtime SHALL return an error

### Requirement 12: Platform Constraints

**User Story:** As a system administrator, I want to understand platform requirements, so that I can run Docksmith in the correct environment.

#### Acceptance Criteria

1. THE Docksmith SHALL run only on Linux operating systems
2. THE Docksmith SHALL require root privileges for namespace isolation operations
3. THE Docksmith SHALL use only Go standard library packages with no external dependencies
4. THE Docksmith SHALL compile with `go build` and pass `go vet` with zero errors and warnings
5. THE Docksmith SHALL not require network access during build or run operations (after base image import)
6. THE Docksmith SHALL produce a single binary executable
