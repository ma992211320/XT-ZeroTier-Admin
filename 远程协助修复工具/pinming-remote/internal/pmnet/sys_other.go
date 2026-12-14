//go:build !windows

package pmnet

func runningPmNet() string       { return "" }
func processRunning(string) bool { return false }
func fileVersion(string) string  { return "" }
func pingHost(string) bool       { return false }
