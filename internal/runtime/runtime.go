package runtime

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"docksmith/internal/image"
	"docksmith/internal/layers"
)

type RunOptions struct {
	RootFS     string
	Command    []string
	Env        []string
	WorkingDir string
	Stdin      io.Reader
	Stdout     io.Writer
	Stderr     io.Writer
}

func RunIsolated(opts RunOptions) (int, error) {
	bin := opts.Command[0]
	if !strings.Contains(bin, "/") {
		pathDirs := []string{"/usr/local/sbin", "/usr/local/bin", "/usr/sbin", "/usr/bin", "/sbin", "/bin"}
		resolved := false
		for _, d := range pathDirs {
			testPath := filepath.Join(opts.RootFS, d, bin)
			if _, err := os.Stat(testPath); err == nil {
				bin = filepath.Join(d, bin)
				resolved = true
				break
			}
		}
		if !resolved {
			bin = "/" + bin // fallback
		}
	} else if !strings.HasPrefix(bin, "/") {
		bin = "/" + bin
	}

	// Resolve symlinks within the rootFS to their actual targets
	// This is necessary for chroot environments where absolute symlinks don't work
	binInRootFS := filepath.Join(opts.RootFS, bin)
	if info, err := os.Lstat(binInRootFS); err == nil && (info.Mode()&os.ModeSymlink) != 0 {
		// It's a symlink, try to resolve it
		target, err := os.Readlink(binInRootFS)
		if err == nil {
			if filepath.IsAbs(target) {
				// Absolute symlink - resolve to path within rootFS
				resolvedPath := filepath.Join(opts.RootFS, target)
				if _, err := os.Stat(resolvedPath); err == nil {
					// Use the relative path from rootFS root
					bin = strings.TrimPrefix(target, "/")
					if !strings.HasPrefix(bin, "/") {
						bin = "/" + bin
					}
				}
			}
		}
	}

	workDir := opts.WorkingDir
	if workDir == "" {
		workDir = "/"
	}

	cmd := exec.Command(bin, opts.Command[1:]...)
	cmd.Env = opts.Env
	cmd.Dir = workDir
	cmd.Stdin = opts.Stdin
	cmd.Stdout = opts.Stdout
	cmd.Stderr = opts.Stderr

	cmd.SysProcAttr = &syscall.SysProcAttr{
		Chroot:       opts.RootFS,
		Cloneflags:   syscall.CLONE_NEWPID | syscall.CLONE_NEWNS,
		Unshareflags: syscall.CLONE_NEWNS,
	}

	err := cmd.Run()
	if err != nil {
		if exitError, ok := err.(*exec.ExitError); ok {
			return exitError.ExitCode(), nil
		}
		return 1, err
	}
	return 0, nil
}

func AssembleRootFS(store *image.Store, manifest *image.Manifest) (string, error) {
	tempDir, err := os.MkdirTemp("", "docksmith-rootfs-*")
	if err != nil {
		return "", err
	}

	for _, layer := range manifest.Layers {
		tarPath := store.LayerPath(layer.Digest)
		if err := layers.ExtractTar(tarPath, tempDir); err != nil {
			os.RemoveAll(tempDir)
			return "", err
		}
	}
	return tempDir, nil
}

func BuildEnvList(imageEnv []string, overrides map[string]string) []string {
	envMap := make(map[string]string)
	for _, e := range imageEnv {
		parts := strings.SplitN(e, "=", 2)
		if len(parts) == 2 {
			envMap[parts[0]] = parts[1]
		}
	}
	for k, v := range overrides {
		envMap[k] = v
	}
	var res []string
	for k, v := range envMap {
		res = append(res, k+"="+v)
	}
	return res
}
