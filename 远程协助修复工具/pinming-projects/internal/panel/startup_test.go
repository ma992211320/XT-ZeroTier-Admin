package panel

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestStartupReportUsesBoundedTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	defer srv.Close()
	c := New(srv.URL)
	c.Timeout = 30 * time.Millisecond
	start := time.Now()
	if err := c.ReportStoragedStartup("id", "refresh", StoragedStartupStatus{State: "failed"}); err == nil {
		t.Fatal("面板不响应时应返回上报失败")
	}
	if time.Since(start) > time.Second {
		t.Fatal("启动状态上报不应长时间阻塞 SCM")
	}
}
