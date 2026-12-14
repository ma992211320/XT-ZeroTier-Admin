//go:build !windows

package wintray

type trayImpl struct{}

func (t *Tray) start() error { return nil }
func (t *Tray) stop()        {}
