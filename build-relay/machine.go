package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

func machineIdentity() (string, error) {
	var identity string
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "windows":
		if output, err := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "(Get-CimInstance Win32_ComputerSystemProduct).UUID").Output(); err == nil {
			identity = strings.TrimSpace(string(output))
		}
	case "darwin":
		if output, err := exec.CommandContext(ctx, "ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output(); err == nil {
			for _, line := range strings.Split(string(output), "\n") {
				if strings.Contains(line, "IOPlatformUUID") {
					identity = strings.TrimSpace(line)
					break
				}
			}
		}
	default:
		if data, err := os.ReadFile("/etc/machine-id"); err == nil {
			identity = strings.TrimSpace(string(data))
		}
	}
	if identity == "" || strings.Trim(strings.ReplaceAll(identity, "-", ""), "0Ff") == "" {
		directory := defaultConfigDir()
		if err := os.MkdirAll(directory, 0700); err != nil {
			return "", err
		}
		file := filepath.Join(directory, "machine-id")
		data, err := os.ReadFile(file)
		if os.IsNotExist(err) {
			data = []byte(token())
			f, createErr := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if createErr == nil {
				_, writeErr := f.Write(data)
				closeErr := f.Close()
				if writeErr != nil {
					return "", writeErr
				}
				if closeErr != nil {
					return "", closeErr
				}
			} else if os.IsExist(createErr) {
				data, err = os.ReadFile(file)
				if err != nil {
					return "", err
				}
			} else {
				return "", createErr
			}
		} else if err != nil {
			return "", err
		}
		identity = string(data)
	}
	hash := sha256.Sum256([]byte("xt-build-machine-v1/" + runtime.GOOS + "/" + strings.ToLower(identity)))
	return hex.EncodeToString(hash[:]), nil
}

func preparedEnvironments(config AgentConfig) []string {
	ready := []string{}
	for id, file := range config.Environments {
		if !identifier.MatchString(id) {
			continue
		}
		if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			ready = append(ready, id)
		}
	}
	sort.Strings(ready)
	return ready
}
