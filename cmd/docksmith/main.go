package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"docksmith/internal/builder"
	"docksmith/internal/cache"
	"docksmith/internal/image"
	"docksmith/internal/runtime"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: docksmith <build|images|rmi|run|import>")
		os.Exit(1)
	}

	homeDir, _ := os.UserHomeDir()
	storeDir := filepath.Join(homeDir, ".docksmith")
	store := image.NewStore(storeDir)
	if err := store.Init(); err != nil {
		fmt.Println("Error initializing store:", err)
		os.Exit(1)
	}

	c, _ := cache.NewCache(store.CacheDir())

	switch os.Args[1] {
	case "build":
		var tag, context string
		var noCache bool
		i := 2
		for i < len(os.Args) {
			if os.Args[i] == "-t" && i+1 < len(os.Args) {
				tag = os.Args[i+1]
				i += 2
			} else if os.Args[i] == "--no-cache" {
				noCache = true
				i++
			} else {
				context = os.Args[i]
				i++
			}
		}

		if tag == "" || context == "" {
			fmt.Println("Usage: docksmith build -t <name:tag> [--no-cache] <context>")
			os.Exit(1)
		}

		absContext, _ := filepath.Abs(context)
		engine := builder.NewEngine(store, c)
		opts := builder.BuildOptions{
			Tag:     tag,
			Context: absContext,
			NoCache: noCache,
			Stdout:  os.Stdout,
		}

		if err := engine.Build(opts); err != nil {
			fmt.Println("Build failed:", err)
			os.Exit(1)
		}

	case "images":
		manifests, err := store.ListManifests()
		if err != nil {
			fmt.Println("Error listing images:", err)
			return
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 4, ' ', 0)
		fmt.Fprintln(w, "NAME\tTAG\tID\tCREATED")
		for _, m := range manifests {
			id := ""
			if strings.HasPrefix(m.Digest, "sha256:") && len(m.Digest) >= 19 {
				id = m.Digest[7:19]
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", m.Name, m.Tag, id, m.Created)
		}
		w.Flush()

	case "rmi":
		if len(os.Args) < 3 {
			fmt.Println("Usage: docksmith rmi <name:tag>")
			return
		}
		parts := strings.SplitN(os.Args[2], ":", 2)
		tag := "latest"
		if len(parts) == 2 {
			tag = parts[1]
		}
		m, err := store.LoadManifest(parts[0], tag)
		if err == nil {
			for _, l := range m.Layers {
				os.Remove(store.LayerPath(l.Digest))
			}
			store.RemoveManifest(parts[0], tag)
			fmt.Printf("Removed %s:%s\n", parts[0], tag)
		} else {
			fmt.Println("Error:", err)
		}

	case "run":
		var args []string
		envOverrides := make(map[string]string)
		i := 2
		for i < len(os.Args) {
			if os.Args[i] == "-e" && i+1 < len(os.Args) {
				parts := strings.SplitN(os.Args[i+1], "=", 2)
				if len(parts) == 2 {
					envOverrides[parts[0]] = parts[1]
				}
				i += 2
			} else {
				args = append(args, os.Args[i])
				i++
			}
		}

		if len(args) < 1 {
			fmt.Println("Usage: docksmith run [-e KEY=VALUE] <name:tag> [cmd...]")
			os.Exit(1)
		}

		parts := strings.SplitN(args[0], ":", 2)
		tag := "latest"
		if len(parts) == 2 {
			tag = parts[1]
		}

		manifest, err := store.LoadManifest(parts[0], tag)
		if err != nil {
			fmt.Println("Error loading image:", err)
			os.Exit(1)
		}

		cmdList := manifest.Config.Cmd
		if len(args) > 1 {
			cmdList = args[1:]
		}

		if len(cmdList) == 0 {
			fmt.Println("Error: no command prescribed by image or command line")
			os.Exit(1)
		}

		rootFS, err := runtime.AssembleRootFS(store, manifest)
		if err != nil {
			fmt.Println("Error assembling rootfs:", err)
			os.Exit(1)
		}

		runOpts := runtime.RunOptions{
			RootFS:     rootFS,
			Command:    cmdList,
			Env:        runtime.BuildEnvList(manifest.Config.Env, envOverrides),
			WorkingDir: manifest.Config.WorkingDir,
			Stdin:      os.Stdin,
			Stdout:     os.Stdout,
			Stderr:     os.Stderr,
		}

		exitCode, err := runtime.RunIsolated(runOpts)
		os.RemoveAll(rootFS)

		if err != nil {
			fmt.Println("Run failed:", err)
		}
		os.Exit(exitCode)

	case "import":
		if len(os.Args) < 5 || os.Args[2] != "base" {
			fmt.Println("Usage: docksmith import base <name:tag> <tar>")
			os.Exit(1)
		}
		if err := importBase(store, os.Args[3], os.Args[4]); err != nil {
			fmt.Println("Error importing:", err)
			os.Exit(1)
		}
	}
}
