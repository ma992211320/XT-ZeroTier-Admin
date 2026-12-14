package main

import (
	"fmt"
	"strconv"
	"strings"
)

type serviceStopSpec struct{ name, regKey, exe, argument string }

const serviceStopNeedsForce = "应用窗口尚未退出，需要确认强制停止"

func boxServiceSpec(key string) (serviceStopSpec, bool) {
	switch key {
	case "usbbridge-host":
		return serviceStopSpec{"UsbBridgeHost", "{BAA86EBF-8873-4AF1-BB40-1F460C9FB906}_is1", "UsbBridge-HOST.exe", "--service"}, true
	case "usbbridge-client":
		return serviceStopSpec{"UsbBridgeClient", "{295B5EC9-4C5D-46B8-85DC-66AE1D535D7A}_is1", "UsbBridge-CLIENT.exe", "--service"}, true
	case "printer":
		return serviceStopSpec{"XTRemotePrint", "{8B4E2C71-5D93-4F0A-A6E8-3C1F9B72D405}_is1", "XTRemotePrint.exe", "-service"}, true
	case "printer-paid":
		return serviceStopSpec{"XTPaidPrint", "{6D2A9F43-8C15-4E7B-B3A0-5F18C6E2D947}_is1", "XTPaidPrint.exe", "-service"}, true
	case "printer-paid-client":
		return serviceStopSpec{"XTPaidPrintClient", "{DADFBEDB-3E83-4EE3-86CB-D83431648213}_is1", "XTPaidPrintClient.exe", "-service"}, true
	}
	return serviceStopSpec{}, false
}
func serviceArgumentMatches(spec serviceStopSpec, command []string) bool {
	return len(command) == 2 && command[0] != "" && strings.EqualFold(command[1], spec.argument)
}
func stopIdentityArg(id stopIdentity) string { return fmt.Sprintf("%d:%d", id.pid, id.created) }
func parseServiceStopTargets(args []string) (map[stopIdentity]bool, error) {
	if len(args) < 1 || args[0] != "force" || len(args) < 2 || len(args) > 65 {
		return nil, fmt.Errorf("强制停止参数无效")
	}
	out := map[stopIdentity]bool{}
	for _, arg := range args[1:] {
		p := strings.Split(arg, ":")
		if len(p) != 2 {
			return nil, fmt.Errorf("进程标识无效")
		}
		pid, e := strconv.ParseUint(p[0], 10, 32)
		if e != nil || pid == 0 {
			return nil, fmt.Errorf("进程编号无效")
		}
		created, e := strconv.ParseUint(p[1], 10, 64)
		if e != nil || created == 0 {
			return nil, fmt.Errorf("进程创建时间无效")
		}
		id := stopIdentity{uint32(pid), created}
		if out[id] {
			return nil, fmt.Errorf("进程标识重复")
		}
		out[id] = true
	}
	return out, nil
}
