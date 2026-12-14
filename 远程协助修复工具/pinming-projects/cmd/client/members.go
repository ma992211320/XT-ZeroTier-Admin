package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"pinming-projects/internal/proto"
)

// 成员页的绑定。嵌套结构一律以 JSON 字符串进出，避免 Wails 丢数据。

func (a *App) requireConn() error {
	if a.cli == nil || !a.cli.Configured() {
		return fmt.Errorf("还没连接储存端")
	}
	return nil
}

func parsePerms(permsJSON string) (map[string]proto.Perm, error) {
	permsJSON = strings.TrimSpace(permsJSON)
	if permsJSON == "" {
		return nil, nil
	}
	out := map[string]proto.Perm{}
	if err := json.Unmarshal([]byte(permsJSON), &out); err != nil {
		return nil, fmt.Errorf("权限格式不正确")
	}
	return out, nil
}

// MembersJSON 成员页数据。
func (a *App) MembersJSON() (string, error) {
	if err := a.requireConn(); err != nil {
		return "", err
	}
	raw, err := a.cli.Members()
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// SetDeputies 覆盖副管理员名单，仅管理员可用。
func (a *App) SetDeputies(ids []int) error {
	if err := a.requireConn(); err != nil {
		return err
	}
	if ids == nil {
		ids = []int{}
	}
	return a.cli.SetDeputies(ids)
}

// SetMemberPerms 按账号（及未验证设备）批量改权限，返回改动的设备数。
func (a *App) SetMemberPerms(accountIDs []int, deviceIDs []string, permsJSON string) (int, error) {
	if err := a.requireConn(); err != nil {
		return 0, err
	}
	perms, err := parsePerms(permsJSON)
	if err != nil {
		return 0, err
	}
	if perms == nil {
		perms = map[string]proto.Perm{}
	}
	return a.cli.SetMemberPerms(proto.MemberPermsReq{AccountIDs: accountIDs, DeviceIDs: deviceIDs, Perms: perms})
}

// ApproveMember 批准待批准设备。permsJSON 为空时按该账号现有权限预填。
func (a *App) ApproveMember(deviceID, permsJSON string) error {
	if err := a.requireConn(); err != nil {
		return err
	}
	perms, err := parsePerms(permsJSON)
	if err != nil {
		return err
	}
	return a.cli.ApproveMember(proto.MemberApproveReq{DeviceID: deviceID, Perms: perms})
}

// RejectMember 拒绝待批准设备。
func (a *App) RejectMember(deviceID string) error {
	if err := a.requireConn(); err != nil {
		return err
	}
	return a.cli.ApproveMember(proto.MemberApproveReq{DeviceID: deviceID, Reject: true})
}
