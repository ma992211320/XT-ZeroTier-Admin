package main

import (
	"encoding/json"
	"strings"
	"testing"

	"pinming-remote/internal/meshagent"
)

// 上报网站的状态里错误文本必须被截短，防止在请求地址中逐轮累积直至撑爆状态接口。
func TestClipTextBoundsReportedError(t *testing.T) {
	long := strings.Repeat("错", maxReportedError*4)
	got := clipText(long, maxReportedError)
	if r := []rune(got); len(r) != maxReportedError+1 || r[len(r)-1] != '…' {
		t.Fatalf("clip length %d", len(r))
	}
	if clipText("短文本", maxReportedError) != "短文本" {
		t.Fatal("short text must be untouched")
	}
	st := meshagent.Status{Error: long}
	st.Error = clipText(st.Error, maxReportedError)
	b, _ := json.Marshal(st)
	if len(b) > 4096 {
		t.Fatalf("reported status still too large: %d bytes", len(b))
	}
}
