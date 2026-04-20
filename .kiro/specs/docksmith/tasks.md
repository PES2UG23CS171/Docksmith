# Implementation Plan: Docksmith

## Overview

This plan implements Docksmith as a container build and runtime system in Go using only the standard library. The implementation follows a bottom-up approach, building foundational packages first (parser, image, cache, layers) before assembling higher-level components (builder, runtime, CLI). Each task builds incrementally with testing integrated throughout.

## Tasks

- [x] 1. Project setup and foundational types
  - Initialize Go module with `go 1.22` and no external dependencies
  - Create directory structure: cmd/docksmith/, internal/{parser,image,cache,layers,builder,runtime}/
  - Define core types in image package: LayerEntry, Config, Manifest, Store
  - _Requirements: 1.6, 12.3, 12.6_

- [x] 2. Implement parser package
  - [x] 2.1 Implement Docksmithfile parser with instruction recognition
    - Create InstructionType constants and Instruction struct
    - Implement ParseFile() to read line-by-line, skip comments/blanks, extract instructions
    - Return errors with line numbers for unrecognized instructions
    - _Requirements: 2.1, 2.2, 2.7_
  
  - [ ]* 2.2 Write property test for parser
    - **Property 6: Parser Instruction Recognition**
    - **Property 7: Parser Error with Line Number**
    - **Property 9: Parser Comment and Blank Line Skipping**
    - **Validates: Requirements 2.1, 2.2, 2.7**
  
  - [x] 2.3 Implement instruction-specific parsers
    - Implement ParseFROM() with tag defaulting to "latest"
    - Implement ParseCOPY() to extract source and destination
    - Implement ParseENV() to validate KEY=VALUE format
    - Implement ParseCMD() to validate JSON array format
    - _Requirements: 2.3, 2.4, 2.5, 2.6_
  
  - [ ]* 2.4 Write property test for FROM tag defaulting
    - **Property 8: FROM Tag Defaulting**
    - **Validates: Requirements 2.3**

- [x] 3. Implement image storage package
  - [x] 3.1 Implement Store with directory management
    - Create Store struct with baseDir field
    - Implement Init() to create images/, layers/, cache/ directories
    - Implement ImagesDir(), LayersDir(), CacheDir() helper methods
    - Implement LayerPath() to convert digest to filename (strip "sha256:" prefix)
    - Implement LayerExists() to check layer file existence
    - Implement NowISO() to return RFC3339 timestamp
    - _Requirements: 3.1, 3.7_
  
  - [x] 3.2 Implement manifest operations
    - Implement SaveManifest() with digest computation algorithm
    - Implement LoadManifest() with clear error for missing files
    - Implement ListManifests() to read all .json files
    - Implement RemoveManifest() to delete manifest file
    - _Requirements: 3.2, 3.3, 3.5, 3.6_
  
  - [ ]* 3.3 Write property tests for image storage
    - **Property 4: Content-Addressable Layer Storage**
    - **Property 5: Manifest Digest Round-Trip**
    - **Validates: Requirements 3.3, 3.4**

- [x] 4. Implement cache package
  - [x] 4.1 Implement cache key computation
    - Create CacheKeyInput struct with all required fields
    - Implement ComputeKey() following exact algorithm: prev, instruction, workdir, sorted ENV, sorted files
    - Use SHA-256 and return "sha256:<hex>" format
    - _Requirements: 5.1, 5.2, 5.3_
  
  - [ ]* 4.2 Write property tests for cache key computation
    - **Property 3: Lexicographic Sorting for Cache Keys**
    - **Property 13: Cache Key Determinism**
    - **Validates: Requirements 5.1, 5.2, 5.3**
  
  - [x] 4.3 Implement cache index persistence
    - Create cacheIndex struct with Entries map
    - Implement NewCache() to load or create index.json
    - Implement Lookup() to return digest or empty string
    - Implement Store() to add entry and persist to disk
    - _Requirements: 5.4, 5.5, 5.6, 5.7_
  
  - [ ]* 4.4 Write property tests for cache persistence
    - **Property 14: Cache Persistence Round-Trip**
    - **Property 15: Cache Lookup Behavior**
    - **Validates: Requirements 5.5, 5.6**

- [x] 5. Checkpoint - Ensure foundational packages work
  - Ensure all tests pass, ask the user if questions arise.



- [x] 6. Implement layers extraction package
  - [x] 6.1 Implement tar extraction with security
    - Implement ExtractTar() to extract tar archives to destination
    - Strip leading "./" from entry names
    - Validate paths to prevent traversal (cleaned target must start with cleaned dest)
    - Handle TypeDir, TypeSymlink, TypeReg/TypeRegA entry types
    - Create parent directories as needed
    - Remove existing files before creating symlinks
    - _Requirements: 8.1, 8.2, 8.3, 8.4, 8.5_
  
  - [ ]* 6.2 Write property tests for tar extraction
    - **Property 12: Path Traversal Prevention**
    - **Property 25: Tar Entry Type Handling**
    - **Property 26: Leading Dot-Slash Stripping**
    - **Property 27: Parent Directory Creation**
    - **Validates: Requirements 8.1, 8.2, 8.3, 8.4**

- [x] 7. Implement builder tar operations
  - [x] 7.1 Implement reproducible tar creation
    - Create TarEntry struct with ArchivePath, HostPath, IsDir, Mode fields
    - Implement CreateLayerTar() to sort entries lexicographically, zero timestamps, compute SHA-256
    - Use io.MultiWriter to compute hash while writing
    - Write to temp file, then move to destination
    - Return "sha256:<hex>" digest and size
    - _Requirements: 4.1, 4.2, 4.3_
  
  - [ ]* 7.2 Write property tests for tar reproducibility
    - **Property 1: Tar Entry Sorting for Reproducibility**
    - **Property 2: Timestamp Zeroing for Reproducibility**
    - **Validates: Requirements 4.1, 4.2, 10.1, 10.2**
  
  - [x] 7.3 Implement file operations
    - Implement HashFile() to compute SHA-256 of file content
    - Implement GlobFiles() to expand glob patterns with * and ** support
    - Implement CollectDirEntries() to walk directory and create TarEntry list
    - _Requirements: 4.4, 4.5, 4.6_
  
  - [ ]* 7.4 Write property tests for file operations
    - **Property 10: Glob Pattern Expansion**
    - **Property 11: File Hash Computation**
    - **Validates: Requirements 4.4, 4.6**

- [x] 8. Implement runtime package
  - [x] 8.1 Implement container execution with isolation
    - Create RunOptions struct with RootFS, Command, Env, WorkingDir, I/O fields
    - Implement RunIsolated() with binary resolution in rootfs PATH
    - Set SysProcAttr with Chroot, CLONE_NEWPID, CLONE_NEWNS flags
    - Default WorkingDir to "/" and PATH to standard directories
    - Handle ExitError to return actual exit code, other errors return 1
    - _Requirements: 7.1, 7.2, 7.4, 7.5, 7.6_
  
  - [ ]* 8.2 Write property tests for runtime
    - **Property 21: Binary Resolution in Rootfs**
    - **Property 23: Exit Code Preservation**
    - **Validates: Requirements 7.2, 7.4**
  
  - [x] 8.3 Implement rootfs assembly and environment handling
    - Implement AssembleRootFS() to create temp dir and extract all layers in order
    - Implement BuildEnvList() to merge image ENV with overrides (overrides take precedence)
    - _Requirements: 7.3, 7.7_
  
  - [ ]* 8.4 Write property tests for environment and layer order
    - **Property 22: Layer Extraction Order**
    - **Property 24: Environment Variable Override Precedence**
    - **Validates: Requirements 7.3, 7.7**

- [x] 9. Checkpoint - Ensure runtime and extraction work
  - Ensure all tests pass, ask the user if questions arise.

- [x] 10. Implement build engine
  - [x] 10.1 Implement build state and options
    - Create BuildOptions struct with Tag, Context, NoCache, Stdout fields
    - Create Engine struct with store and cache fields
    - Create internal buildState struct to track layers, envState, workDir, cmd, prevLayerDigest, cacheMiss, createdAt
    - Implement NewEngine() constructor
    - _Requirements: 6.1_
  
  - [x] 10.2 Implement FROM instruction handler
    - Load base manifest from store (error if not found)
    - Copy base layers to build state
    - Inherit base config ENV and WorkingDir
    - Set prevLayerDigest to base manifest digest
    - Print step without cache status or timing
    - _Requirements: 6.1, 11.1_
  
  - [x] 10.3 Implement WORKDIR, ENV, CMD instruction handlers
    - WORKDIR: Update workDir state, no layer creation
    - ENV: Parse and update envState, no layer creation
    - CMD: Parse JSON array and update cmd state, no layer creation
    - Print steps without cache status or timing
    - _Requirements: 6.2, 6.3, 6.4_
  
  - [ ]* 10.4 Write property test for non-layer instructions
    - **Property 16: WORKDIR/ENV/CMD No Layer Creation**
    - **Validates: Requirements 6.2, 6.3, 6.4**
  
  - [x] 10.5 Implement COPY instruction handler with caching
    - Compute cache key including file hashes
    - Check cache: if hit and !NoCache and !cacheMiss, reuse layer and print [CACHE HIT]
    - If miss: set cacheMiss=true, assemble rootfs, ensure workDir exists, glob sources, create delta tar
    - Clean up temp rootfs immediately (not with defer)
    - Print [CACHE MISS] with timing
    - Update cache and prevLayerDigest
    - _Requirements: 6.5, 6.8, 11.3_
  
  - [x] 10.6 Implement RUN instruction handler with caching
    - Compute cache key (no file hashes)
    - Check cache: if hit and !NoCache and !cacheMiss, reuse layer and print [CACHE HIT]
    - If miss: set cacheMiss=true, assemble rootfs, ensure workDir exists
    - Take before snapshot, run command with RunIsolated(), check exit code
    - Take after snapshot, compute delta, create layer tar (empty if no changes)
    - Clean up temp rootfs immediately
    - Print [CACHE MISS] with timing
    - Update cache and prevLayerDigest
    - _Requirements: 6.6, 6.9, 6.10_
  
  - [ ]* 10.7 Write property tests for build caching
    - **Property 17: Cache Miss Propagation**
    - **Property 18: RUN Command Failure Handling**
    - **Validates: Requirements 6.7, 6.10, 11.4**
  
  - [x] 10.8 Implement build orchestration and manifest assembly
    - Implement Build() to parse Docksmithfile and execute instructions
    - Print step progress: "Step N/T : <TYPE> <args>"
    - After all instructions: build config.Env sorted by key
    - Determine createdAt: preserve if !cacheMiss and existing manifest exists, else use NowISO()
    - Create manifest, compute digest, save
    - Print success: "Successfully built <12-char-id> <name>:<tag> (<total>s)"
    - _Requirements: 6.11, 6.12, 6.13, 6.14, 6.15, 6.16_
  
  - [ ]* 10.9 Write property tests for manifest assembly
    - **Property 19: Manifest ENV Sorting**
    - **Property 20: Timestamp Preservation on Full Cache Hit**
    - **Validates: Requirements 6.11, 6.12**
  
  - [x] 10.10 Implement helper functions
    - Implement assembleTempRootFS(layerList []LayerEntry) to extract layers to temp dir
    - Implement snapshotFilesystem() to walk and hash all files
    - Implement computeDelta() to find changed/new files
    - _Requirements: 6.8, 6.9_

- [x] 11. Checkpoint - Ensure build engine works
  - Ensure all tests pass, ask the user if questions arise.



- [x] 12. Implement Docker image import
  - [x] 12.1 Implement import functionality
    - Create importBase() function in cmd/docksmith/import.go
    - Extract Docker tar to temp directory
    - Parse manifest.json to get config path, repo tags, and layer paths
    - Read config JSON to extract Env, Cmd, WorkingDir
    - For each layer: compute SHA-256, copy to layers/ (skip if exists), record digest and size
    - Handle both old format (<hash>/layer.tar) and OCI format (blobs/sha256/<hash>)
    - Build Docksmith manifest with NowISO() timestamp
    - Compute manifest digest and save
    - Clean up temp directory
    - _Requirements: 9.1, 9.2, 9.3, 9.4, 9.5, 9.6, 9.7_
  
  - [ ]* 12.2 Write property tests for import
    - **Property 28: Docker Manifest Parsing**
    - **Property 29: Docker Config Extraction**
    - **Property 30: Layer Deduplication on Import**
    - **Property 31: Docker Layer Path Format Compatibility**
    - **Validates: Requirements 9.2, 9.3, 9.5, 9.6**

- [x] 13. Implement CLI interface
  - [x] 13.1 Implement main.go with subcommand routing
    - Parse subcommands: build, images, rmi, run, import
    - Initialize store at ~/.docksmith/
    - Route to appropriate handler functions
    - _Requirements: 1.1, 1.7_
  
  - [x] 13.2 Implement build subcommand
    - Parse flags: -t <name:tag> (required), --no-cache
    - Parse positional arg: <context> (required)
    - Convert context to absolute path
    - Initialize store and cache
    - Create engine and call Build()
    - _Requirements: 1.1_
  
  - [x] 13.3 Implement images subcommand
    - List all manifests from store
    - Format output using text/tabwriter: NAME, TAG, ID (12-char), CREATED
    - _Requirements: 1.2_
  
  - [x] 13.4 Implement rmi subcommand
    - Parse <name:tag> argument
    - Load manifest to get layer digests
    - Remove each layer file (warn if missing, don't fail)
    - Remove manifest file
    - Print "Removed <name>:<tag>"
    - _Requirements: 1.3_
  
  - [x] 13.5 Implement run subcommand
    - Parse -e KEY=VALUE flags (repeatable)
    - Parse <name:tag> and optional [cmd...] arguments
    - Load manifest
    - Determine command: cmdOverride > manifest.Config.Cmd (error if neither)
    - Build environment list with overrides
    - Assemble rootfs, run isolated, clean up rootfs
    - Exit with container exit code
    - _Requirements: 1.4_
  
  - [x] 13.6 Implement import subcommand
    - Parse arguments: base <name:tag> <image.tar>
    - Delegate to importBase() function
    - _Requirements: 1.5_
  
  - [ ]* 13.7 Write property tests for CLI
    - **Property 1: Build Subcommand Argument Parsing** (from 1.1)
    - **Property 2: Images Output Format** (from 1.2)
    - **Property 3: RMI Removal** (from 1.3)
    - **Validates: Requirements 1.1, 1.2, 1.3**

- [x] 14. Create sample application
  - [x] 14.1 Create sample-app/Docksmithfile
    - Use all 6 instructions: FROM python:3.11-alpine, WORKDIR /app, ENV (3 vars), COPY, RUN, CMD
    - _Requirements: 2.1_
  
  - [x] 14.2 Create sample-app/app.py
    - Print banner and output
    - Print GREETING, TARGET, APP_MODE environment variables
    - Print current working directory
    - Write /tmp/container-was-here.txt to demonstrate isolation
    - Exit with code 0
    - _Requirements: 7.8_

- [x] 15. Create setup script
  - [x] 15.1 Create setup.sh
    - Build docksmith binary if not exists
    - Check if python:3.11-alpine already imported, exit early if so
    - Download image using docker save or skopeo
    - Run docksmith import base
    - Run docksmith images to confirm
    - Print demo command sequence
    - _Requirements: 1.5, 1.6_

- [x] 16. Create documentation
  - [x] 16.1 Create README.md
    - Document project overview and architecture
    - Document CLI commands and usage
    - Document Docksmithfile syntax
    - Include demo walkthrough (8 steps)
    - Document platform requirements (Linux, root, no external deps)
    - _Requirements: 12.1, 12.2, 12.3_

- [x] 17. Final integration and reproducibility testing
  - [ ]* 17.1 Write property tests for end-to-end reproducibility
    - **Property 32: Build Reproducibility**
    - **Property 33: Cached Build Manifest Reproducibility**
    - **Validates: Requirements 10.4, 10.5**
  
  - [x] 17.2 Verify build constraints
    - Run go build ./... and verify success
    - Run go vet ./... and verify zero warnings
    - Verify go.mod has no external dependencies
    - Verify single binary output
    - _Requirements: 1.6, 12.3, 12.4, 12.6_
  
  - [x] 17.3 Manual testing walkthrough
    - Run setup.sh to import base image
    - Build sample-app (cold cache)
    - Rebuild sample-app (warm cache)
    - Modify app.py and rebuild (partial cache)
    - List images
    - Run container
    - Run with -e overrides
    - Verify /tmp/container-was-here.txt doesn't exist on host
    - Remove image
    - _Requirements: 1.1, 1.2, 1.3, 1.4, 7.8_

- [x] 18. Final checkpoint - Complete system verification
  - Ensure all tests pass, ask the user if questions arise.

## Notes

- Tasks marked with `*` are optional and can be skipped for faster MVP
- Each task references specific requirements for traceability
- Checkpoints ensure incremental validation
- Property tests validate universal correctness properties
- Unit tests validate specific examples and edge cases
- The implementation follows a bottom-up approach: foundational packages first, then higher-level components
- Import cycle is prevented by placing ExtractTar in separate layers package
- All tar operations must sort entries and zero timestamps for reproducibility
- Cache keys must sort ENV and file paths lexicographically
- Build engine must clean up temp rootfs immediately after each step (not with defer in loop)
