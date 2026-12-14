package srv

import (
	"strings"
	"time"

	"pinming-projects/internal/ipname"
	"pinming-projects/internal/store"
)

const panelNamesCache = "ip-names.json"

func panelNamesSource(st store.Settings) string {
	return ipname.DeviceSource(st.PanelBase, st.PanelToken, st.NetworkID)
}

// SyncPanelNames refreshes account names and the separately displayed ZeroTier names.
func (s *Server) SyncPanelNames(timeout time.Duration) (int, ipname.Result) {
	s.panelNamesMu.Lock()
	defer s.panelNamesMu.Unlock()
	st := s.st.Settings()
	nwid := strings.ToLower(strings.TrimSpace(st.NetworkID))
	if strings.TrimSpace(st.PanelBase) == "" || strings.TrimSpace(st.PanelToken) == "" || nwid == "" {
		return 0, ipname.Result{}
	}
	res := ipname.LoadForStorage(st.PanelBase, st.PanelToken, nwid, s.st.SysPath(panelNamesCache), timeout)
	if panelNamesSource(st) != panelNamesSource(s.st.Settings()) {
		return 0, ipname.Result{}
	}
	return s.st.SetDisplayNames(res.Names), res
}

func (s *Server) cachedPanelDeviceNames() ipname.DeviceNames {
	st := s.st.Settings()
	return ipname.CachedDeviceNames(strings.TrimSpace(st.PanelBase), strings.TrimSpace(st.PanelToken),
		strings.TrimSpace(st.NetworkID), s.st.SysPath(panelNamesCache))
}
