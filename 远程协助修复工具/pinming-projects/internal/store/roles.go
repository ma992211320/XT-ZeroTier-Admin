package store

import "sort"

// SetOwnerAccount 记下激活本机的账号为管理员。id<=0（没有许可）时不动，
// 网站暂时连不上也沿用上次记下的管理员。
func (s *Store) SetOwnerAccount(id int) error {
	if id <= 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := &s.cfg.Settings
	if st.OwnerAccountID == id {
		return nil
	}
	st.OwnerAccountID = id
	st.OwnerAccountName = ""
	st.DeputyAccountIDs = withoutInt(st.DeputyAccountIDs, id)
	return s.save()
}

// SetDeputies 覆盖副管理员名单。管理员本人不会出现在名单里。
func (s *Store) SetDeputies(ids []int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := &s.cfg.Settings
	st.DeputyAccountIDs = cleanDeputies(ids, st.OwnerAccountID)
	return s.save()
}

// IsDeputy 账号是否为副管理员。
func (st Settings) IsDeputy(id int) bool {
	if id <= 0 {
		return false
	}
	for _, v := range st.DeputyAccountIDs {
		if v == id {
			return true
		}
	}
	return false
}

// LegacyAdminCount 还勾着旧「管理员」、尚未登录本站转成副管理员的设备数。
func (s *Store) LegacyAdminCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, d := range s.cfg.Devices {
		if d.Admin {
			n++
		}
	}
	return n
}

// migrateLegacyAdminLocked 设备勾过旧「管理员」且刚验过账号时，把账号转成副管理员。
func (s *Store) migrateLegacyAdminLocked(d *Device) {
	if d == nil || !d.Admin || d.AccountID <= 0 {
		return
	}
	st := &s.cfg.Settings
	if d.AccountID != st.OwnerAccountID && !st.IsDeputy(d.AccountID) {
		st.DeputyAccountIDs = append(st.DeputyAccountIDs, d.AccountID)
	}
	d.Admin = false
}

func cleanDeputies(ids []int, owner int) []int {
	seen := map[int]bool{}
	out := []int{}
	for _, id := range ids {
		if id <= 0 || id == owner || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	sort.Ints(out)
	return out
}

func withoutInt(in []int, v int) []int {
	out := in[:0:0]
	for _, x := range in {
		if x != v {
			out = append(out, x)
		}
	}
	return out
}
