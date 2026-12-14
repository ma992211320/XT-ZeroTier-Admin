//go:build !windows

package winplace

func doFixWebClient() (string, error) {
	return "", errUnsupported
}
