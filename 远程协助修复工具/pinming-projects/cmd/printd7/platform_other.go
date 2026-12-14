//go:build !windows

package main

import "errors"

func openBrowser(string) error { return errors.New("只支持 Windows") }
func showError(string)         {}
func ensureFirewall(int) error { return nil }
func removeFirewall()          {}
