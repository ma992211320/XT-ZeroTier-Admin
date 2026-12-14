package srv

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
	"pinming-projects/internal/winsys"
)

// 局域网直连：同一路由器下没必要绕 ZeroTier，速度只受网线（百兆/千兆/万兆）限制。
// 储存端在 hello 里报出自己正在监听的局域网地址，用户端同网段就先验身份再切过去。

// lanAddrsFn 枚举本机局域网地址，测试里替换。
var lanAddrsFn = winsys.LANAddrs

// lanAddrs 正在监听的局域网地址（带前缀）。开关关着或没监听就是空。
func (s *Server) lanAddrs() []string {
	if !s.st.Settings().LANDirectOn() {
		return nil
	}
	listening := map[string]bool{}
	for _, ip := range s.ListenAddrs() {
		listening[ip] = true
	}
	var out []string
	for _, a := range lanAddrsFn() {
		if listening[a.IP.String()] {
			out = append(out, a.HostCIDR())
		}
	}
	return out
}

// speedBlock 测速数据：128 KiB 随机内容反复发。随机是为了 ZeroTier 的压缩占不到便宜，
// 块比 LZ4 的 64 KiB 窗口大，重复也压不掉。
var speedBlock = func() []byte {
	b := make([]byte, 128<<10)
	_, _ = rand.Read(b)
	return b
}()

// handleRouteSpeed 测速：用户端分别从虚拟网和局域网地址各拉一段，挑快的那条走。
// 要令牌：用户端只在验过身份的地址上测。
func (s *Server) handleRouteSpeed(w http.ResponseWriter, r *http.Request, _ *store.Device) {
	n, _ := strconv.Atoi(r.URL.Query().Get("bytes"))
	if n <= 0 || n > 16<<20 {
		n = 4 << 20
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(n))
	for n > 0 {
		k := len(speedBlock)
		if n < k {
			k = n
		}
		if _, err := w.Write(speedBlock[:k]); err != nil {
			return
		}
		n -= k
	}
}

// RouteProveMAC 双方各自计算的应答：HMAC(令牌哈希, 前缀 + 随机数)。
// 令牌哈希口径同 store.HashToken，用户端拿令牌明文复算。
func RouteProveMAC(tokenHash, nonce string) string {
	m := hmac.New(sha256.New, []byte(tokenHash))
	m.Write([]byte(proto.RouteProveLabel + nonce))
	return hex.EncodeToString(m.Sum(nil))
}

// handleRouteProve 公开接口：证明「我就是你注册过的那台储存端」。
// 不认识的设备也回一个随机值，不泄露设备是否存在。
func (s *Server) handleRouteProve(w http.ResponseWriter, r *http.Request) {
	if !s.proveLimit.allow(clientIP(r)) {
		fail(w, http.StatusTooManyRequests, "请求太频繁，请稍后再试")
		return
	}
	var req proto.RouteProveReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if len(req.Nonce) < 16 || len(req.Nonce) > 128 {
		fail(w, http.StatusBadRequest, "随机数长度不对")
		return
	}
	key := s.st.DeviceTokenHash(req.DeviceID)
	if key == "" {
		b := make([]byte, 32)
		_, _ = rand.Read(b)
		key = hex.EncodeToString(b)
	}
	ok(w, proto.RouteProveResp{MAC: RouteProveMAC(key, req.Nonce)})
}
