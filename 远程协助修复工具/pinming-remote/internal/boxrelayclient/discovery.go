package boxrelayclient

import (
	"bytes"
	"encoding/json"
	"net"
	"net/netip"
	"strings"
)

type adapter struct {
	index int
	mac   net.HardwareAddr
	ips   []netip.Addr
	up    bool
}

func parseLocal(info, nets []byte, adapters []adapter) (map[string]Local, error) {
	var status struct {
		Address string
	}
	var networks []struct {
		Nwid, ID, MAC, Type, Status string
		AssignedAddresses           []string
	}
	nets = bytes.TrimSpace(nets)
	if len(nets) == 0 || nets[0] != '[' || json.Unmarshal(info, &status) != nil || !validHex(status.Address, 10) || json.Unmarshal(nets, &networks) != nil || len(networks) > 512 {
		return nil, ErrLocalResponse
	}
	out := map[string]Local{}
	// info.online reports connectivity to root infrastructure. Local peers
	// may still be reachable while roots are unavailable. Network status,
	// adapter state and short authoritative directory leases gate each link.
	ambiguous := map[string]bool{}
	for _, n := range networks {
		id := n.Nwid
		if id == "" {
			id = n.ID
		}
		if !validHex(id, 16) || n.ID != "" && n.ID != id || n.Status != "OK" || n.Type != "PRIVATE" {
			continue
		}
		mac, err := net.ParseMAC(n.MAC)
		if err != nil || len(mac) != 6 || mac[0]&1 != 0 || bytes.Equal(mac, make([]byte, 6)) {
			continue
		}
		assigned := map[netip.Addr]bool{}
		for _, ip := range n.AssignedAddresses {
			p, err := netip.ParsePrefix(ip)
			if err == nil && p.Addr().Is4() && p.Addr().IsGlobalUnicast() {
				assigned[p.Addr()] = true
			}
		}
		var choices []Local
		for _, a := range adapters {
			if !a.up || a.index <= 0 || !bytes.Equal(mac, a.mac) {
				continue
			}
			for _, ip := range a.ips {
				if assigned[ip] {
					choices = append(choices, Local{id, status.Address, ip, a.index})
				}
			}
		}
		if len(choices) != 1 {
			continue
		}
		if _, ok := out[id]; ok {
			ambiguous[id] = true
		}
		out[id] = choices[0]
	}
	for id := range ambiguous {
		delete(out, id)
	}
	count := map[netip.Addr]int{}
	ifaces := map[int]int{}
	for _, l := range out {
		count[l.IP]++
		ifaces[l.IfIndex]++
	}
	for id, l := range out {
		if count[l.IP] > 1 || ifaces[l.IfIndex] > 1 {
			delete(out, id)
			continue
		}
		// The same IP on an unrelated interface is equally ambiguous.
		for _, a := range adapters {
			if !a.up || a.index == l.IfIndex {
				continue
			}
			for _, ip := range a.ips {
				if ip == l.IP {
					delete(out, id)
				}
			}
		}
	}
	return out, nil
}

func systemAdapters() ([]adapter, error) {
	all, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	result := make([]adapter, 0, len(all))
	for _, n := range all {
		a := adapter{index: n.Index, mac: n.HardwareAddr, up: n.Flags&net.FlagUp != 0}
		addrs, err := n.Addrs()
		if err != nil {
			return nil, err
		}
		for _, ip := range addrs {
			s := strings.SplitN(ip.String(), "/", 2)[0]
			v, err := netip.ParseAddr(s)
			if err == nil {
				a.ips = append(a.ips, v.Unmap())
			}
		}
		result = append(result, a)
	}
	return result, nil
}
