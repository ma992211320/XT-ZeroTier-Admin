//go:build !windows

package prodlock

func processRunning(string) bool { return false }

func productName(string) string { return "" }
