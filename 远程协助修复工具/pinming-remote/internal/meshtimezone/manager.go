// Package meshtimezone journals reversible, explicitly enabled Windows timezone
// changes. UTC clock, browser language, fonts and application TZ variables remain
// outside this feature.
package meshtimezone

import (
	"errors"
	"fmt"
	"regexp"
)

var ErrNoJournal = errors.New("no timezone recovery journal")
var validID = regexp.MustCompile(`^[A-Za-z0-9 .()+_-]{1,128}$`)

type State struct {
	ID          string `json:"id"`
	DSTDisabled bool   `json:"dstDisabled"`
}

func (s State) Valid() bool { return validID.MatchString(s.ID) }

type Journal struct {
	Version     int    `json:"version"`
	Original    State  `json:"original"`
	Managed     State  `json:"managed"`
	Pending     *State `json:"pending,omitempty"`
	Restoring   bool   `json:"restoring"`
	RestoreFrom State  `json:"restoreFrom"`
}
type Backend interface {
	Current() (State, error)
	Set(State) error
}
type Store interface {
	Load() (Journal, error)
	Save(Journal) error
	Clear() error
}
type Manager struct {
	System Backend
	Store  Store
	Allow  func(State) bool
}

func ForCountry(country string) (State, string, error) {
	switch country {
	case "KR":
		return State{ID: "Korea Standard Time"}, "Asia/Seoul", nil
	case "JP":
		return State{ID: "Tokyo Standard Time"}, "Asia/Tokyo", nil
	case "SG":
		return State{ID: "Singapore Standard Time"}, "Asia/Singapore", nil
	}
	return State{}, "", fmt.Errorf("出口地区 %q 尚无明确时区映射，保留当前时区", country)
}

var usZones = map[string]string{
	"America/Los_Angeles": "Pacific Standard Time",
	"America/Denver":      "Mountain Standard Time",
	"America/Phoenix":     "US Mountain Standard Time",
	"America/Chicago":     "Central Standard Time",
	"America/New_York":    "Eastern Standard Time",
	"America/Anchorage":   "Alaskan Standard Time",
	"Pacific/Honolulu":    "Hawaiian Standard Time",
}

func (o Observation) Target() (State, string, error) {
	if o.Country == "US" {
		if id, ok := usZones[o.IANA]; ok {
			return State{ID: id}, o.IANA, nil
		}
		return State{}, "", fmt.Errorf("美国出口尚未取得支持的具体时区，保留当前时区")
	}
	return ForCountry(o.Country)
}

func allowedTarget(state State) bool {
	for _, country := range []string{"KR", "JP", "SG"} {
		expected, _, _ := ForCountry(country)
		if state == expected {
			return true
		}
	}
	for _, id := range usZones {
		if state == (State{ID: id}) {
			return true
		}
	}
	return false
}
func (m Manager) allowed(state State) bool {
	if m.Allow != nil {
		return m.Allow(state)
	}
	return allowedTarget(state)
}
func (m Manager) load() (Journal, error) {
	j, err := m.Store.Load()
	if errors.Is(err, ErrNoJournal) {
		return Journal{}, nil
	}
	if err != nil {
		return j, err
	}
	if j.Version != 1 || !j.Original.Valid() || (j.Managed.ID != "" && !m.allowed(j.Managed)) || (j.Pending != nil && !j.Pending.Valid()) || (j.Restoring && !j.RestoreFrom.Valid()) {
		return j, fmt.Errorf("时区恢复记录无效，未修改系统")
	}
	if j.Pending != nil && !m.allowed(*j.Pending) && (!j.Restoring || *j.Pending != j.Original) {
		return j, fmt.Errorf("时区恢复记录包含非允许目标")
	}
	return j, nil
}

func (m Manager) Ensure(target State) error {
	if !m.allowed(target) {
		return fmt.Errorf("不支持的自动时区目标")
	}
	j, err := m.load()
	if err != nil {
		return err
	}
	if j.Restoring {
		if err = m.Restore(); err != nil {
			return err
		}
		return m.Ensure(target)
	}
	current, err := m.System.Current()
	if err != nil {
		return err
	}
	if !current.Valid() {
		return fmt.Errorf("无法保存当前系统时区，未修改设置")
	}
	if j.Version == 0 {
		j = Journal{Version: 1, Original: current}
	} else {
		owned := current == j.Managed || (j.Pending != nil && current == *j.Pending) || (j.Managed.ID == "" && current == j.Original)
		if !owned {
			return fmt.Errorf("时区已被用户或系统更改，暂停跟随；关闭开关后重新开启可重新接管")
		}
	}
	if j.Managed == target && current == target && j.Pending == nil {
		return nil
	}
	j.Pending = &target
	if err = m.Store.Save(j); err != nil {
		return err
	}
	if current != target {
		if err = m.System.Set(target); err != nil {
			return err
		}
	}
	actual, err := m.System.Current()
	if err != nil {
		return err
	}
	if actual != target {
		return fmt.Errorf("时区设置未通过读取校验")
	}
	j.Managed = target
	j.Pending = nil
	return m.Store.Save(j)
}

func (m Manager) Restore() error {
	j, err := m.load()
	if err != nil || j.Version == 0 {
		return err
	}
	current, err := m.System.Current()
	if err != nil {
		return err
	}
	owned := current == j.Managed || (j.Pending != nil && current == *j.Pending) || (j.Managed.ID == "" && current == j.Original)
	if j.Restoring {
		owned = current == j.RestoreFrom || current == j.Original
	}
	if !owned {
		return m.Store.Clear()
	} // Preserve later manual/OS changes.
	if !j.Restoring {
		j.Restoring = true
		j.RestoreFrom = current
		j.Pending = &j.Original
		if err = m.Store.Save(j); err != nil {
			return err
		}
	}
	if current != j.Original {
		if err = m.System.Set(j.Original); err != nil {
			return err
		}
	}
	actual, err := m.System.Current()
	if err != nil {
		return err
	}
	if actual != j.Original {
		return fmt.Errorf("原时区恢复校验失败，记录已保留")
	}
	return m.Store.Clear()
}
