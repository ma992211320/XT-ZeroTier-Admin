package boxrelaydriver

import (
	"fmt"
	"net/netip"
	"sort"
	"strings"
)

// SetupFailure identifies the failed operation without formatting the underlying
// error, which may include an adapter address or the path to a driver file.
type SetupFailure struct {
	Stage string
	Cause error
}

func (e *SetupFailure) Error() string { return e.Stage }
func (e *SetupFailure) Unwrap() error { return e.Cause }

// Start with both the assigned source address and the verified interface. Each
// destination is an active, authenticated member of this specific network.
func Filter(index int, local netip.Addr, peers []netip.Addr) (string, error) {
	if index <= 0 || !local.Is4() || !local.IsGlobalUnicast() || len(peers) == 0 || len(peers) > 256 {
		return "", fmt.Errorf("invalid capture scope")
	}
	dest := make([]string, 0, len(peers))
	for _, peer := range peers {
		if !peer.Is4() || !peer.IsGlobalUnicast() || peer == local {
			return "", fmt.Errorf("invalid capture peer")
		}
		dest = append(dest, "ip.DstAddr == "+peer.String())
	}
	sort.Strings(dest)
	return fmt.Sprintf("outbound and ip and tcp and !loopback and !impostor and ifIdx == %d and ip.SrcAddr == %s and (%s)", index, local, strings.Join(dest, " or ")), nil
}

// WinDivert's compiled filter has a finite instruction budget. Disjoint
// filters avoid losing coverage in a large roster of non-contiguous addresses.
func Filters(index int, local netip.Addr, peers []netip.Addr) ([]string, error) {
	const groupSize = 30
	if len(peers) == 0 || len(peers) > 256 {
		return nil, fmt.Errorf("invalid capture roster")
	}
	seen := make(map[netip.Addr]bool, len(peers))
	for _, p := range peers {
		if seen[p] {
			return nil, fmt.Errorf("duplicate capture peer")
		}
		seen[p] = true
	}
	var result []string
	for len(peers) > 0 {
		n := min(groupSize, len(peers))
		s, err := Filter(index, local, peers[:n])
		if err != nil {
			return nil, err
		}
		result = append(result, s)
		peers = peers[n:]
	}
	return result, nil
}
