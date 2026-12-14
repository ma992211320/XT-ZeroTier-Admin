package meshagent

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

// 网络错误文本不得携带请求地址：地址的查询参数含上一轮状态，否则错误会逐轮自我嵌套。
func TestNetworkErrorTextDropsRequestURL(t *testing.T) {
	inner := errors.New("dial tcp: lookup zero.kj1001.top: no such host")
	ue := &url.Error{Op: "Get", URL: "https://zero.kj1001.top/api/desktop/mesh/config?status=%7B%22error%22%3A%22old%22%7D", Err: inner}
	got := networkErrorText(ue)
	if got != inner.Error() {
		t.Fatalf("want inner error only, got %q", got)
	}
	if strings.Contains(got, "status=") {
		t.Fatal("request URL leaked into error text")
	}
	plain := errors.New("context deadline exceeded")
	if networkErrorText(plain) != plain.Error() {
		t.Fatal("non-url errors must pass through unchanged")
	}
}
