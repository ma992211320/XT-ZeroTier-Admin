//go:build !windows

package main

import "os"

func mirrorDirectoryID(*os.File, os.FileInfo) (uint64, bool) { return 0, false }

func mirrorJournalChanges(root, previous string, visit func(uint64, uint64, string, bool) error) (string, bool, error) {
	return "", false, nil
}
