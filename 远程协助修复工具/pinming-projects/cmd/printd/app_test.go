package main

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestHostAddrs(t *testing.T) {
	got := hostAddrs("192.168.3.250", []string{"10.147.17.5", "192.168.3.250"})
	want := []string{"10.147.17.5", "192.168.3.250"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if got := hostAddrs("10.1.1.1", nil); !reflect.DeepEqual(got, []string{"10.1.1.1"}) {
		t.Fatal(got)
	}
}

// 界面脚本里 $('xxx') 用到的元素，页面里都得有，否则点了没反应
func TestFrontendIDsExist(t *testing.T) {
	html, err := os.ReadFile("frontend/dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	js, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`\$\('([A-Za-z0-9_-]+)'\)`).FindAllStringSubmatch(string(js), -1) {
		if !strings.Contains(string(html), `id="`+m[1]+`"`) {
			t.Errorf("index.html 缺少 id=%q", m[1])
		}
	}
	// 绑定的后端方法都要存在
	for _, m := range regexp.MustCompile(`api\(\)\.([A-Za-z]+)\(`).FindAllStringSubmatch(string(js), -1) {
		if _, ok := reflect.TypeOf(&App{}).MethodByName(m[1]); !ok {
			t.Errorf("App 没有方法 %s", m[1])
		}
	}
}
