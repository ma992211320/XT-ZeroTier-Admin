//go:build !windows

package meshtransport

import (
	"errors"
	"os"
)

type unsupported struct{}

func newBackend() backend { return unsupported{} }
func (unsupported) Snapshot() (networkSnapshot, error) {
	return networkSnapshot{}, errors.New("ZeroTier transport routes require Windows")
}
func (unsupported) Add(Route) error            { return errors.New("unsupported") }
func (unsupported) DeleteExact(Route) error    { return errors.New("unsupported") }
func (unsupported) Best(string) (Route, error) { return Route{}, errors.New("unsupported") }
func replaceFile(src, dst string) error        { return os.Rename(src, dst) }
