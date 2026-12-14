package store

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// DeviceRemark 是管理员按设备保存的本地联系信息。
type DeviceRemark struct {
	Name    string `json:"name,omitempty"`
	Company string `json:"company,omitempty"`
	Branch  string `json:"branch,omitempty"`
	Phone   string `json:"phone,omitempty"`
	Other   string `json:"other,omitempty"`
}

// SetDeviceRemark 单独保存备注，设备的审批状态和授权资料由各自的接口管理。
func (s *Store) SetDeviceRemark(id string, remark DeviceRemark) error {
	for _, field := range []struct {
		value     *string
		label     string
		max       int
		multiline bool
	}{
		{&remark.Name, "名称", 80, false},
		{&remark.Company, "公司", 120, false},
		{&remark.Branch, "分公司", 120, false},
		{&remark.Phone, "电话", 50, false},
		{&remark.Other, "其他信息", 1000, true},
	} {
		v := strings.TrimSpace(*field.value)
		if field.multiline {
			v = strings.ReplaceAll(v, "\r\n", "\n")
		}
		if utf8.RuneCountInString(v) > field.max {
			return fmt.Errorf("%s最多填写 %d 个字符", field.label, field.max)
		}
		for _, r := range v {
			if unicode.IsControl(r) && !(field.multiline && (r == '\n' || r == '\t')) {
				return fmt.Errorf("%s包含无效字符", field.label)
			}
		}
		*field.value = v
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.cfg.Devices[id]
	if d == nil {
		return ErrNotFound
	}
	if d.Remark == remark {
		return nil
	}
	previous := d.Remark
	d.Remark = remark
	if err := s.save(); err != nil {
		d.Remark = previous
		return err
	}
	return nil
}
