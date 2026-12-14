//go:build !windows

package main

func scanBackground() func() { return func() {} }
