package main

import (
	"encoding/json"
	"errors"
	"net"
	"regexp"
	"strings"
)

type networkItem struct {
	MAC       string   `json:"mac,omitempty"`
	Paused    bool     `json:"paused"`
	CanPause  bool     `json:"canPause"`
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Status    string   `json:"status"`
	Addresses []string `json:"assignedAddresses"`
}

func validNetworkID(id string) bool { return regexp.MustCompile(`^[0-9a-fA-F]{16}$`).MatchString(id) }
func parseNetworks(raw string) ([]networkItem, error) {
	var items []networkItem
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &items); err != nil {
		return nil, errors.New("无法读取网络列表，请授权读取本机状态或检查 ZeroTier 服务")
	}
	if items == nil {
		items = []networkItem{}
	}
	return items, nil
}

func validNetworkMAC(s string) bool {
	m, err := net.ParseMAC(s)
	return err == nil && len(m) == 6 && m.String() == strings.ToLower(s)
}

type networkAdapter struct {
	mac, guid string
	disabled  bool
}

func findNetworkAdapter(mac string, adapters []networkAdapter) (networkAdapter, error) {
	if !validNetworkMAC(mac) {
		return networkAdapter{}, errors.New("网络虚拟网卡地址无效")
	}
	var chosen networkAdapter
	count := 0
	for _, a := range adapters {
		if strings.EqualFold(mac, a.mac) {
			chosen = a
			count++
		}
	}
	if count != 1 {
		return networkAdapter{}, errors.New("无法唯一识别该网络的 ZeroTier 虚拟网卡，请刷新后重试")
	}
	return chosen, nil
}
