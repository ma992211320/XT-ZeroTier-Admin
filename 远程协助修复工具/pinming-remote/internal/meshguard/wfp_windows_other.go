//go:build windows && !amd64

package meshguard

import "fmt"

func Apply(rules []Rule) error { return fmt.Errorf("应用出口保护第一版仅支持 Windows x64") }
func InterfaceLUID(index int) (uint64, error) {
	return 0, fmt.Errorf("应用出口保护第一版仅支持 Windows x64")
}

func StartIPv6Guard(_, _ string, _ ...OverlayRoute) (func(), error) {
	return nil, fmt.Errorf("IPv6 出口保护仅支持 Windows x64")
}
