package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	realGit := os.Getenv("XT_NATIVE_REAL_GIT")
	self, err := os.Executable()
	if err != nil || realGit == "" || strings.EqualFold(filepath.Clean(realGit), filepath.Clean(self)) {
		fmt.Fprintln(os.Stderr, "XT native Git requires the original Git executable")
		os.Exit(1)
	}
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "fetch" {
		depth := false
		precise := false
		local := false
		for _, arg := range args[1:] {
			if arg == "--unshallow" || arg == "--depth" || strings.HasPrefix(arg, "--depth=") {
				depth = true
			}
			ref := strings.SplitN(strings.TrimPrefix(arg, "+"), ":", 2)[0]
			if len(ref) == 40 {
				if _, err := hex.DecodeString(ref); err == nil {
					precise = true
				}
			}
		}
		if configuration := os.Getenv("XT_NATIVE_GIT_SOURCE_CACHE"); configuration != "" {
			data, err := os.ReadFile(configuration)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			var caches map[string]string
			if err := json.Unmarshal(data, &caches); err != nil {
				fmt.Fprintln(os.Stderr, "Invalid verified Git source cache map:", err)
				os.Exit(1)
			}
			for i, arg := range args {
				key := strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(arg, "/"), ".git"))
				if directory := caches[key]; directory != "" {
					path := filepath.ToSlash(directory)
					if !strings.HasPrefix(path, "/") {
						path = "/" + path
					}
					args[i] = (&url.URL{Scheme: "file", Path: path}).String()
					local = true
					fmt.Fprintln(os.Stderr, "[XT native] Using verified local source cache:", key)
					break
				}
			}
		}
		if !depth && (precise || local) {
			args = append([]string{"fetch", "--depth=1"}, args[1:]...)
			fmt.Fprintln(os.Stderr, "[XT native] Fetching the fixed source commit with depth 1")
		}
		if local {
			args = append([]string{"-c", "protocol.file.allow=always"}, args...)
		}
	}
	command := exec.Command(realGit, args...)
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := command.Run(); err != nil {
		if failure, ok := err.(*exec.ExitError); ok && failure.ExitCode() >= 0 {
			os.Exit(failure.ExitCode())
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
