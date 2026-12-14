package main

import (
	"encoding/json"
	"errors"
	"net"
	"regexp"
	"strings"
)

type networkItem struct {
	MAC            string   `json:"mac,omitempty"`
	PortDeviceName string   `json:"portDeviceName,omitempty"`
	InterfaceIndex uint32   `json:"interfaceIndex,omitempty"`
	Paused         bool     `json:"paused"`
	CanPause       bool     `json:"canPause"`
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Status         string   `json:"status"`
	Addresses      []string `json:"assignedAddresses"`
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

func networkReadFailure(output string) string {
	output = strings.ToLower(strings.TrimSpace(output))
	if strings.Contains(output, "authtoken.secret") || strings.HasPrefix(output, "401 ") || strings.HasPrefix(output, "403 ") {
		return "permission"
	}
	return "unreadable"
}

func validNetworkMAC(s string) bool {
	m, err := net.ParseMAC(s)
	return err == nil && len(m) == 6 && m.String() == strings.ToLower(s)
}

type networkAdapter struct {
	mac, guid, deviceName string
	index                 uint32
	disabled              bool
}

func findNetworkAdapter(mac, deviceName string, adapters []networkAdapter) (networkAdapter, error) {
	if !validNetworkMAC(mac) {
		return networkAdapter{}, errors.New("网络虚拟网卡地址无效")
	}
	var chosen networkAdapter
	count := 0
	deviceName = strings.TrimSpace(deviceName)
	hasDeviceName := deviceName != "" && deviceName != "[ConvertInterfaceLuidToName() failed]"
	for _, a := range adapters {
		if !strings.EqualFold(mac, a.mac) || (hasDeviceName && !strings.EqualFold(deviceName, a.deviceName)) {
			continue
		}
		chosen = a
		count++
	}
	if count != 1 {
		return networkAdapter{}, errors.New("无法唯一识别该网络的 ZeroTier 虚拟网卡，请刷新后重试")
	}
	return chosen, nil
}
