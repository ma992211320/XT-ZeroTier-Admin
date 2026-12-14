//go:build !windows

package rprint

import "os"

func securePaidDir() error                   { return os.MkdirAll(DataDir(), 0700) }
func protectPaid(b []byte) ([]byte, error)   { return b, nil }
func unprotectPaid(b []byte) ([]byte, error) { return b, nil }

func EnsurePaidDriver() error                         { return errNotWindows }
func EnsurePaidDriverWithProgress(func(string)) error { return errNotWindows }
func CurrentPaidJobIdentity(string) string            { return "" }
