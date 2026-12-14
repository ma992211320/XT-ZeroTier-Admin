//go:build !unix && !windows

package store

import "os"

// The binding still identifies the configured and resolved paths on platforms
// that do not expose the directory's filesystem identity.
func scanSyncDirIdentity(_ *os.File) (string, error) {
	return "", nil
}
