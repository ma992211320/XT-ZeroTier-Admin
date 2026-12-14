package store

import (
	"fmt"
	"strings"
	"time"
)

// DriveLockTTL 无心跳超过此时长即视为解锁。测试可改。
var DriveLockTTL = 15 * time.Minute

// DriveLock 一条打开加锁记录。
type DriveLock struct {
	Path      string `json:"path"`
	AccountID int    `json:"accountId"`
	DeviceID  string `json:"deviceId"`
	Machine   string `json:"machine"`
	Name      string `json:"name"`
	LastBeat  string `json:"lastBeat"`
}

type driveLocksFile struct {
	Locks []DriveLock `json:"locks"`
}

type lockError struct {
	Lock DriveLock
}

func (e *lockError) Error() string {
	who := e.Lock.Name
	if who == "" {
		who = "另一台设备"
	}
	machine := e.Lock.Machine
	if machine == "" {
		machine = "未知电脑"
	}
	return who + " 正在 " + machine + " 编辑"
}

func (e *lockError) Unwrap() error { return ErrDriveLocked }

func errLockedBy(l DriveLock) error {
	return &lockError{Lock: l}
}

func (s *Store) driveLocksPath() string {
	return s.SysPath(DriveDir, DriveLocksFile)
}

func parseBeat(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	if t, err := time.ParseInLocation(TimeFormat, s, time.Local); err == nil {
		return t
	}
	return time.Time{}
}

func lockFresh(l DriveLock, now time.Time) bool {
	t := parseBeat(l.LastBeat)
	if t.IsZero() {
		return false
	}
	return now.Sub(t) < DriveLockTTL
}

// PurgeStaleDriveLocks 清掉超时锁。每次加锁/清单/上传都会先走这里。
func (s *Store) PurgeStaleDriveLocks() int {
	s.driveLockMu.Lock()
	defer s.driveLockMu.Unlock()
	return s.purgeStaleDriveLocksLocked()
}

func (s *Store) purgeStaleDriveLocksLocked() int {
	now := time.Now()
	all := s.readDriveLocks()
	kept := make([]DriveLock, 0, len(all))
	n := 0
	for _, l := range all {
		if lockFresh(l, now) {
			kept = append(kept, l)
			continue
		}
		n++
	}
	if n > 0 {
		_ = s.writeDriveLocks(kept)
	}
	return n
}

func (s *Store) lookupDriveLock(accountID int, rel string) (DriveLock, bool) {
	s.driveLockMu.Lock()
	defer s.driveLockMu.Unlock()
	s.purgeStaleDriveLocksLocked()
	now := time.Now()
	for _, l := range s.readDriveLocks() {
		if l.AccountID == accountID && l.Path == rel && lockFresh(l, now) {
			return l, true
		}
	}
	return DriveLock{}, false
}

func (s *Store) driveLockMap(accountID int) map[string]DriveLock {
	s.driveLockMu.Lock()
	defer s.driveLockMu.Unlock()
	s.purgeStaleDriveLocksLocked()
	now := time.Now()
	out := map[string]DriveLock{}
	for _, l := range s.readDriveLocks() {
		if l.AccountID == accountID && lockFresh(l, now) {
			out[l.Path] = l
		}
	}
	return out
}

func (s *Store) listDriveLocks(accountID int) []DriveLock {
	m := s.driveLockMap(accountID)
	out := make([]DriveLock, 0, len(m))
	for _, l := range m {
		out = append(out, l)
	}
	return out
}

// LockDrive 先锁后开。同设备续租；他设备占锁则失败。
func (s *Store) LockDrive(accountID int, rel, deviceID, machine, name string) (DriveLock, error) {
	_, norm, err := s.DriveAbs(accountID, rel)
	if err != nil {
		return DriveLock{}, err
	}
	if deviceID == "" {
		return DriveLock{}, fmt.Errorf("缺少设备")
	}
	s.driveLockMu.Lock()
	defer s.driveLockMu.Unlock()
	s.purgeStaleDriveLocksLocked()
	now := time.Now()
	all := s.readDriveLocks()
	beat := now.Format(time.RFC3339)
	for i, l := range all {
		if l.AccountID != accountID || l.Path != norm {
			continue
		}
		if !lockFresh(l, now) {
			continue
		}
		if l.DeviceID != deviceID {
			return DriveLock{}, errLockedBy(l)
		}
		l.Machine = machine
		l.Name = name
		l.LastBeat = beat
		all[i] = l
		if err := s.writeDriveLocks(all); err != nil {
			return DriveLock{}, err
		}
		return l, nil
	}
	item := DriveLock{
		Path: norm, AccountID: accountID, DeviceID: deviceID,
		Machine: machine, Name: name, LastBeat: beat,
	}
	all = append(all, item)
	if err := s.writeDriveLocks(all); err != nil {
		return DriveLock{}, err
	}
	return item, nil
}

// HeartbeatDrive 同设备续租。
func (s *Store) HeartbeatDrive(accountID int, rel, deviceID string) (DriveLock, error) {
	_, norm, err := s.DriveAbs(accountID, rel)
	if err != nil {
		return DriveLock{}, err
	}
	s.driveLockMu.Lock()
	defer s.driveLockMu.Unlock()
	s.purgeStaleDriveLocksLocked()
	now := time.Now()
	all := s.readDriveLocks()
	for i, l := range all {
		if l.AccountID != accountID || l.Path != norm {
			continue
		}
		if !lockFresh(l, now) {
			continue
		}
		if l.DeviceID != deviceID {
			return DriveLock{}, errLockedBy(l)
		}
		l.LastBeat = now.Format(time.RFC3339)
		all[i] = l
		if err := s.writeDriveLocks(all); err != nil {
			return DriveLock{}, err
		}
		return l, nil
	}
	return DriveLock{}, fmt.Errorf("还没有锁定这个文件")
}

// UnlockDrive 同设备解锁。admin 为真时不校验设备。
func (s *Store) UnlockDrive(accountID int, rel, deviceID string, admin bool) error {
	_, norm, err := s.DriveAbs(accountID, rel)
	if err != nil {
		return err
	}
	s.driveLockMu.Lock()
	defer s.driveLockMu.Unlock()
	s.purgeStaleDriveLocksLocked()
	all := s.readDriveLocks()
	kept := make([]DriveLock, 0, len(all))
	found := false
	for _, l := range all {
		if l.AccountID == accountID && l.Path == norm {
			if !admin && l.DeviceID != deviceID {
				return errLockedBy(l)
			}
			found = true
			continue
		}
		kept = append(kept, l)
	}
	if !found {
		return nil
	}
	return s.writeDriveLocks(kept)
}

func (s *Store) removeDriveLock(accountID int, rel string) {
	s.removeDriveLocksUnder(accountID, rel)
}

func (s *Store) removeDriveLocksUnder(accountID int, rel string) {
	s.driveLockMu.Lock()
	defer s.driveLockMu.Unlock()
	all := s.readDriveLocks()
	kept := make([]DriveLock, 0, len(all))
	for _, l := range all {
		if l.AccountID == accountID && (l.Path == rel || strings.HasPrefix(l.Path, rel+"/")) {
			continue
		}
		kept = append(kept, l)
	}
	_ = s.writeDriveLocks(kept)
}

// AllDriveLocks 当前未过期的锁（管理页）。
func (s *Store) AllDriveLocks() []DriveLock {
	s.driveLockMu.Lock()
	defer s.driveLockMu.Unlock()
	s.purgeStaleDriveLocksLocked()
	now := time.Now()
	var out []DriveLock
	for _, l := range s.readDriveLocks() {
		if lockFresh(l, now) {
			out = append(out, l)
		}
	}
	if out == nil {
		out = []DriveLock{}
	}
	return out
}
