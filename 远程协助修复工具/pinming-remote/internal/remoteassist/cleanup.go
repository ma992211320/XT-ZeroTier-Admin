package remoteassist

import (
	"os"
	"path/filepath"
)

// TaskSetup is the elevated task run once per PC: remove an installed official
// RustDesk (service, Program Files folder, service profile config), then
// install the Pinming build as a boot-time service so the device is online
// without anyone opening the remote window.
const TaskSetup = "remote-setup"

const cleanedMarker = ".official-cleaned"

// Cleaned reports whether the one-time removal of the official RustDesk ran.
func Cleaned(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, cleanedMarker))
	return err == nil
}

func markCleaned(dir string) error {
	return os.WriteFile(filepath.Join(dir, cleanedMarker), []byte(Version+"-"+Build+"\n"), 0600)
}

// userLeftovers are the per-user traces of the official RustDesk: the portable
// packer's unpack folder and the official config folder. The Pinming build
// uses %APPDATA%\PinmingRemote instead.
func userLeftovers(appData, localAppData string) []string {
	var out []string
	if localAppData != "" {
		out = append(out, filepath.Join(localAppData, "rustdesk"))
	}
	if appData != "" {
		out = append(out, filepath.Join(appData, "RustDesk"))
	}
	return out
}
