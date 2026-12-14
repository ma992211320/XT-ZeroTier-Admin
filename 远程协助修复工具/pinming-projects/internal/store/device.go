package store

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// 身份模型：用户端首次运行生成一枚 32 字节随机密钥（设备令牌），此后每次
// 请求都带着它。储存端只存 sha256，和面板 assist_tokens 的做法一致，
// 库被拷走也拿不到可用令牌。
//
// deviceID 是机器指纹，只用于识别「同一台机器重装」和界面显示，不作为凭证。
// 已批准的设备槽位不允许被另一把密钥顶掉，否则知道机器名就能冒名顶替。

// MaxPendingDevices 待批准设备上限。
const MaxPendingDevices = 100

var (
	// ErrDevicePending 设备还没被管理员批准。
	ErrDevicePending = errors.New("设备等待管理员批准")
	// ErrDeviceRevoked 设备已被吊销。
	ErrDeviceRevoked = errors.New("设备已被吊销，请联系管理员")
	// ErrDeviceSuspended 设备被熔断冻结。
	ErrDeviceSuspended = errors.New("设备已被冻结，请联系管理员")
	// ErrBadToken 令牌无效。
	ErrBadToken = errors.New("令牌无效")
	// ErrDeviceTaken 设备 ID 已被另一把密钥占用。
	ErrDeviceTaken = errors.New("该机器已注册过且已批准。若是重装，请管理员先吊销旧设备")
	// ErrTooManyPending 待批准设备太多。
	ErrTooManyPending = errors.New("待批准的设备太多，请管理员先在「权限」里处理后再申请")
)

// NewSecret 生成一枚设备令牌明文（用户端调用，只在本机保存）。
func NewSecret() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return hex.EncodeToString([]byte(newID() + newID() + newID() + newID()))
	}
	return hex.EncodeToString(b[:])
}

// HashToken 令牌哈希。
func HashToken(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

// Register 注册或刷新一台设备。返回设备当前状态；已批准的设备直接可用。
func (s *Store) Register(deviceID, machine, user, ip, secret string) (*Device, error) {
	return s.RegisterWithZeroTier(deviceID, machine, user, ip, secret, "")
}

// RegisterWithZeroTier records the optional node address for display lookups.
func (s *Store) RegisterWithZeroTier(deviceID, machine, user, ip, secret, nodeID string) (*Device, error) {
	if deviceID == "" || secret == "" {
		return nil, errors.New("注册信息不完整")
	}
	nodeID = strings.ToLower(strings.TrimSpace(nodeID))
	if len(nodeID) != 10 {
		nodeID = ""
	} else if _, err := hex.DecodeString(nodeID); err != nil {
		nodeID = ""
	}
	h := HashToken(secret)

	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.cfg.Devices[deviceID]
	if d == nil {
		// 注册接口不需要令牌：限住待批准总数，别让网内任何人把权限页刷满
		pending := 0
		for _, x := range s.cfg.Devices {
			if x.Status == "pending" {
				pending++
			}
		}
		if pending >= MaxPendingDevices {
			return nil, ErrTooManyPending
		}
		d = &Device{
			ID:             deviceID,
			Machine:        machine,
			User:           user,
			IP:             ip,
			TokenHash:      h,
			Status:         "pending",
			Perms:          map[string]Perm{},
			CreatedAt:      now(),
			ZeroTierNodeID: nodeID,
		}
		s.cfg.Devices[deviceID] = d
		if err := s.save(); err != nil {
			return nil, err
		}
		return d, nil
	}

	if subtle.ConstantTimeCompare([]byte(d.TokenHash), []byte(h)) != 1 {
		// 密钥对不上：只有还没批准（或已吊销）的槽位才允许被重新占用
		if d.Status == "approved" || d.Status == "suspended" {
			return nil, ErrDeviceTaken
		}
		// 换了密钥重新占用（重装或吊销后重申请）：旧权限一律清空，
		// 管理员误点批准也拿不到原来的权限；吊销过的标出来提醒管理员
		if d.Status == "revoked" {
			d.Note = "曾被吊销，重新申请（" + now() + "）"
		}
		d.TokenHash = h
		d.Status = "pending"
		d.Perms = map[string]Perm{}
		d.ZeroTierNodeID = ""
	}
	if nodeID != "" {
		d.ZeroTierNodeID = nodeID
	}
	d.Machine = machine
	d.User = user
	d.IP = ip
	d.LastSeenAt = now()
	if err := s.save(); err != nil {
		return nil, err
	}
	return d, nil
}

// AuthByToken 用令牌换设备。返回的错误可直接展示给用户。
func (s *Store) AuthByToken(secret string) (*Device, error) {
	if secret == "" {
		return nil, ErrBadToken
	}
	h := HashToken(secret)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, d := range s.cfg.Devices {
		if subtle.ConstantTimeCompare([]byte(d.TokenHash), []byte(h)) != 1 {
			continue
		}
		switch d.Status {
		case "approved":
			return d, nil
		case "pending":
			return nil, ErrDevicePending
		case "suspended":
			return nil, ErrDeviceSuspended
		default:
			return nil, ErrDeviceRevoked
		}
	}
	return nil, ErrBadToken
}

// TouchDevice 记录最后活跃时间与 IP。频繁调用，失败不算错。
func (s *Store) TouchDevice(id, ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.cfg.Devices[id]; d != nil {
		d.LastSeenAt = now()
		if ip != "" {
			d.IP = ip
		}
	}
}

// NoteClientVersion 记下用户端版本（只改内存，随下次保存落库）。
func (s *Store) NoteClientVersion(id, ver string) {
	if len(ver) > 32 {
		ver = ver[:32]
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.cfg.Devices[id]; d != nil {
		d.ClientVersion = ver
	}
}

// ListDevices 列出全部设备。返回的是副本，调用方改不动内部状态。
func (s *Store) ListDevices() []*Device {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Device, 0, len(s.cfg.Devices))
	for _, d := range s.cfg.Devices {
		c := *d
		c.TokenHash = "" // 绝不外泄
		c.Perms = map[string]Perm{}
		for k, v := range d.Perms {
			c.Perms[k] = v
		}
		out = append(out, &c)
	}
	return sortedByName(out, func(x *Device) string { return x.Status + x.Machine })
}

// DeviceByID 取单个设备（含令牌哈希，仅服务端内部使用）。
func (s *Store) DeviceByID(id string) (*Device, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if d := s.cfg.Devices[id]; d != nil {
		return d, nil
	}
	return nil, ErrNotFound
}

// DeviceTokenHash 设备令牌哈希，只给局域网验身份做 HMAC 密钥用，不得回给任何接口。
// 设备不存在返回空串。
func (s *Store) DeviceTokenHash(id string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if d := s.cfg.Devices[id]; d != nil {
		return d.TokenHash
	}
	return ""
}

// SetDeviceStatus 改设备状态（approved/revoked/suspended/pending）。
func (s *Store) SetDeviceStatus(id, status, note string) error {
	switch status {
	case "approved", "revoked", "suspended", "pending":
	default:
		return fmt.Errorf("未知状态: %s", status)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.cfg.Devices[id]
	if d == nil {
		return ErrNotFound
	}
	d.Status = status
	d.Note = note
	return s.save()
}

// SetPerms 覆盖设备的权限矩阵。只接受已存在的共享 ID。
func (s *Store) SetPerms(id string, perms map[string]Perm) error {
	return s.SetPermsBy(id, perms, "管理员")
}

// SetPermsBy 同 SetPerms，并记下修改人。
func (s *Store) SetPermsBy(id string, perms map[string]Perm, by string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.cfg.Devices[id]
	if d == nil {
		return ErrNotFound
	}
	s.setPermsLocked(d, s.cleanPermsLocked(perms), by)
	return s.save()
}

// SetPermsByAccounts 一次改这些账号名下全部已批准设备的权限，返回改动的设备数。
func (s *Store) SetPermsByAccounts(ids []int, perms map[string]Perm, by string) (int, error) {
	want := map[int]bool{}
	for _, id := range ids {
		if id > 0 {
			want[id] = true
		}
	}
	if len(want) == 0 {
		return 0, errors.New("没有选中成员")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	clean := s.cleanPermsLocked(perms)
	n := 0
	for _, d := range s.cfg.Devices {
		if d.Status != "approved" || d.AccountVerifiedUntil <= 0 || !want[d.AccountID] {
			continue
		}
		s.setPermsLocked(d, clean, by)
		n++
	}
	if n == 0 {
		return 0, errors.New("选中的成员名下没有已批准的设备")
	}
	return n, s.save()
}

// AccountPerms 账号名下最近改过权限的已批准设备的权限，批准新设备时预填用。
func (s *Store) AccountPerms(accountID int) map[string]Perm {
	out := map[string]Perm{}
	if accountID <= 0 {
		return out
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var pick *Device
	for _, d := range s.cfg.Devices {
		if d.Status != "approved" || d.AccountID != accountID || d.AccountVerifiedUntil <= 0 {
			continue
		}
		if pick == nil || d.PermsUpdatedAt > pick.PermsUpdatedAt ||
			(d.PermsUpdatedAt == pick.PermsUpdatedAt && d.ID < pick.ID) {
			pick = d
		}
	}
	if pick != nil {
		for k, v := range pick.Perms {
			out[k] = v
		}
	}
	return out
}

func (s *Store) cleanPermsLocked(perms map[string]Perm) map[string]Perm {
	clean := map[string]Perm{}
	for shareID, p := range perms {
		if _, err := s.shareByIDLocked(shareID); err != nil {
			continue
		}
		if !p.Download && !p.Upload && !p.Delete {
			continue
		}
		clean[shareID] = p
	}
	return clean
}

func (s *Store) setPermsLocked(d *Device, clean map[string]Perm, by string) {
	cp := make(map[string]Perm, len(clean))
	for k, v := range clean {
		cp[k] = v
	}
	d.Perms = cp
	d.PermsUpdatedBy = strings.TrimSpace(by)
	d.PermsUpdatedAt = now()
}

// SetDeviceAdmin 储存端「管理员」勾选。设备已验证本站账号时改的是该账号的副管理员身份，
// 未验证的设备才记在设备上，等它登录后再转成副管理员。
func (s *Store) SetDeviceAdmin(id string, admin bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.cfg.Devices[id]
	if d == nil {
		return ErrNotFound
	}
	if acc := d.VerifiedAccountID(); acc > 0 {
		st := &s.cfg.Settings
		d.Admin = false
		if acc == st.OwnerAccountID {
			return s.save()
		}
		if admin && !st.IsDeputy(acc) {
			st.DeputyAccountIDs = cleanDeputies(append(st.DeputyAccountIDs, acc), st.OwnerAccountID)
		}
		if !admin {
			st.DeputyAccountIDs = withoutInt(st.DeputyAccountIDs, acc)
		}
		return s.save()
	}
	d.Admin = admin
	return s.save()
}

// SetDeviceAccountName 写入用户端登录后上报的账号姓名。
func (s *Store) SetDeviceAccountName(id, name string) error {
	return s.SetDeviceProfile(id, name, -1)
}

// SetDeviceProfile 写入本站姓名与账号 ID。accountID < 0 表示不改账号 ID。
func (s *Store) SetDeviceProfile(id, name string, accountID int) error {
	name = strings.TrimSpace(name)
	if name == "" && accountID < 0 {
		return errors.New("姓名不能为空")
	}
	if name != "" && len([]rune(name)) > 32 {
		return errors.New("姓名过长")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.cfg.Devices[id]
	if d == nil {
		return ErrNotFound
	}
	changed := false
	if name != "" && d.AccountName != name {
		d.AccountName = name
		changed = true
	}
	if accountID >= 0 && d.AccountID != accountID {
		d.AccountID = accountID
		changed = true
	}
	if !changed {
		return nil
	}
	return s.save()
}

// SetDeviceIdentity 写入网站身份票验过的账号。until 为身份失效的 unix 秒。
func (s *Store) SetDeviceIdentity(id string, accountID int, name string, until int64) error {
	if accountID <= 0 {
		return errors.New("账号编号无效")
	}
	name = strings.TrimSpace(name)
	if len([]rune(name)) > 32 {
		name = string([]rune(name)[:32])
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.cfg.Devices[id]
	if d == nil {
		return ErrNotFound
	}
	st := &s.cfg.Settings
	ownerName := accountID == st.OwnerAccountID && name != "" && st.OwnerAccountName != name
	if d.AccountID == accountID && d.AccountVerifiedUntil == until && !d.Admin &&
		(name == "" || d.AccountName == name) && !ownerName {
		return nil
	}
	d.AccountID = accountID
	if name != "" {
		d.AccountName = name
	}
	d.AccountVerifiedUntil = until
	if ownerName {
		st.OwnerAccountName = name
	}
	s.migrateLegacyAdminLocked(d)
	return s.save()
}

// ClearDeviceIdentity 用户端退出本站登录后，去掉这台设备的已验证账号。
func (s *Store) ClearDeviceIdentity(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.cfg.Devices[id]
	if d == nil {
		return ErrNotFound
	}
	if d.AccountID == 0 && d.AccountVerifiedUntil == 0 {
		return nil
	}
	d.AccountID = 0
	d.AccountVerifiedUntil = 0
	return s.save()
}

// VerifiedAccountID 身份票有效期内的账号编号；未验证或已过期为 0。
func (d *Device) VerifiedAccountID() int {
	if d == nil || d.AccountID <= 0 || d.AccountVerifiedUntil <= 0 {
		return 0
	}
	if time.Now().Unix() > d.AccountVerifiedUntil {
		return 0
	}
	return d.AccountID
}

// SetDisplayNames 批量写入面板拉来的人名（IP -> 人名）。
func (s *Store) SetDisplayNames(ipNames map[string]string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, d := range s.cfg.Devices {
		if name := ipNames[d.IP]; name != "" && d.DisplayName != name {
			d.DisplayName = name
			n++
		}
	}
	if n > 0 {
		_ = s.save()
	}
	return n
}

// DeleteDevice 彻底删除一台设备记录。
func (s *Store) DeleteDevice(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.cfg.Devices[id]; !ok {
		return ErrNotFound
	}
	delete(s.cfg.Devices, id)
	return s.save()
}

// Can 返回设备在某共享上的权限。管理员一律全放行。
func (d *Device) Can(shareID string) Perm {
	if d.Admin {
		return Perm{Download: true, Upload: true, Delete: true, Move: true, Cloud: true}
	}
	return d.Perms[shareID]
}

// ShownName 优先账号姓名，其次网络备注。
func (d *Device) ShownName() string {
	if d.AccountName != "" {
		return d.AccountName
	}
	return d.DisplayName
}

// Label 界面上显示的设备名：优先账号姓名，其次网络备注，回落机器名。
func (d *Device) Label() string {
	if n := d.ShownName(); n != "" {
		return n + "（" + d.Machine + "）"
	}
	return d.Machine
}
