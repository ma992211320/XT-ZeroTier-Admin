//go:build !windows

package main

func openScanChangeWatch(string) scanChangeWatch { return nil }
