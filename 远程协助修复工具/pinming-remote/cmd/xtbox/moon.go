package main

import (
	"encoding/json"
	"errors"
	"strings"
)

type zeroTierMoon struct {
	ID      string `json:"id"`
	Waiting bool   `json:"waiting"`
	Roots   []struct {
		Identity string `json:"identity"`
	} `json:"roots"`
}

type zeroTierPeer struct {
	Address string `json:"address"`
	Paths   []struct {
		Active      bool  `json:"active"`
		Expired     bool  `json:"expired"`
		LastReceive int64 `json:"lastReceive"`
	} `json:"paths"`
}

func readNetworkMoons(networks []networkItem, localAddress string, cli func(...string) string) map[string]string {
	statuses := make(map[string]string)
	for _, network := range networks {
		if validNetworkID(network.ID) {
			id := strings.ToLower(network.ID[:10])
			if strings.EqualFold(id, localAddress) {
				statuses[id] = "local"
			} else {
				statuses[id] = "unknown"
			}
		}
	}
	if len(statuses) == 0 || (len(statuses) == 1 && statuses[strings.ToLower(localAddress)] == "local") {
		return statuses
	}

	var moons []zeroTierMoon
	if err := json.Unmarshal([]byte(cli("-j", "listmoons")), &moons); err != nil || moons == nil {
		return statuses
	}
	for id, status := range statuses {
		if status != "local" {
			statuses[id] = "not_joined"
		}
	}

	joined := make(map[string]zeroTierMoon)
	for _, moon := range moons {
		// ZeroTier returns a 16-digit world ID padded with zeros.
		id := strings.ToLower(moon.ID)
		if len(id) == 16 && strings.HasPrefix(id, "000000") {
			id = id[6:]
		}
		if statuses[id] != "not_joined" {
			continue
		}
		if moon.Waiting {
			statuses[id] = "joining"
			continue
		}
		statuses[id] = "joined_unknown"
		joined[id] = moon
	}
	if len(joined) == 0 {
		return statuses
	}

	var peers []zeroTierPeer
	if err := json.Unmarshal([]byte(cli("-j", "listpeers")), &peers); err != nil || peers == nil {
		return statuses
	}
	active := make(map[string]bool)
	for _, peer := range peers {
		for _, path := range peer.Paths {
			if path.Active && !path.Expired && path.LastReceive > 0 {
				active[strings.ToLower(peer.Address)] = true
				break
			}
		}
	}
	for id, moon := range joined {
		if len(moon.Roots) == 0 {
			continue
		}
		statuses[id] = "unreachable"
		for _, root := range moon.Roots {
			address, _, _ := strings.Cut(root.Identity, ":")
			if active[strings.ToLower(address)] {
				statuses[id] = "normal"
				break
			}
		}
	}
	return statuses
}

func orbitNetworkMoon(networkID string, cli func(...string) string) error {
	if !validNetworkID(networkID) || networkID[:10] == "0000000000" {
		return errors.New("网络 ID 无效")
	}
	networks, err := parseNetworks(cli("-j", "listnetworks"))
	if err != nil {
		return err
	}
	for _, network := range networks {
		if strings.EqualFold(network.ID, networkID) {
			moonID := strings.ToLower(network.ID[:10])
			if strings.TrimSpace(cli("orbit", moonID, moonID)) != "200 orbit OK" {
				return errors.New("加入 Moon 失败，请检查 ZeroTier 服务后重试")
			}
			return nil
		}
	}
	return errors.New("本机尚未加入该网络，请刷新网络状态")
}
