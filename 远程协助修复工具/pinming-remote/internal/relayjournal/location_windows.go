package relayjournal

import (
	"golang.org/x/sys/windows"
	"path/filepath"
)

const ServiceName = "XTBoxRelay"

// The service holds a packet filter and runs elevated. Its files must never be
// loaded from the customizable UI installation directory or from %PATH%.
func InstallDir() (string, error) {
	pf, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFilesX64, 0)
	if err != nil {
		return "", err
	}
	return filepath.Join(pf, ServiceName), nil
}
