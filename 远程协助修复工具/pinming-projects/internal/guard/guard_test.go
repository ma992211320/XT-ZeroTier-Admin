package guard

import (
	"bytes"
	"math/rand"
	"strings"
	"testing"
	"time"
)

func TestCheckNameBlocksExecutables(t *testing.T) {
	for _, n := range []string{
		"病毒.exe", "脚本.bat", "a.PS1", "宏.vbs", "installer.msi",
		"报告.pdf.exe", "x.lnk", "库.dll",
	} {
		if v := CheckName(n); v.OK {
			t.Errorf("CheckName(%q) 应当拦截", n)
		}
	}
}

func TestCheckNameBlocksRansomSignatures(t *testing.T) {
	for _, n := range []string{
		"图纸.dwg.locky", "合同.docx.encrypted", "报告.wncry",
		"HOW_TO_RECOVER_FILES.txt", "_readme.txt", "help_decrypt.html",
	} {
		if v := CheckName(n); v.OK {
			t.Errorf("CheckName(%q) 应当拦截勒索特征", n)
		}
	}
}

func TestCheckNameAllowsNormalFiles(t *testing.T) {
	for _, n := range []string{
		"施工图 2026-08.dwg", "投标文件.pdf", "预算表.xlsx",
		"中标通知书.doc", "现场照片.jpg", "资料.zip", "模型.rvt",
	} {
		if v := CheckName(n); !v.OK {
			t.Errorf("CheckName(%q) 不该拦截: %s", n, v.Reason)
		}
	}
}

func TestEntropyRange(t *testing.T) {
	if e := Entropy(bytes.Repeat([]byte{0x41}, 10000)); e != 0 {
		t.Errorf("全同字节的熵应为 0，得到 %f", e)
	}
	// 均匀随机数据熵应接近 8
	r := rand.New(rand.NewSource(1))
	buf := make([]byte, 200000)
	r.Read(buf)
	if e := Entropy(buf); e < 7.99 {
		t.Errorf("随机数据的熵应接近 8，得到 %f", e)
	}
	if e := Entropy(nil); e != 0 {
		t.Errorf("空样本的熵应为 0，得到 %f", e)
	}
}

func TestCheckContentFlagsEncryptedDocument(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	enc := make([]byte, 100000)
	r.Read(enc)

	// .dwg 本该是结构化数据，全随机内容 = 已被加密
	if v := CheckContent("图纸.dwg", enc); v.OK {
		t.Error("高熵的 .dwg 应被判为可疑")
	}
	// 同样的随机内容，扩展名是 zip 就不该报——压缩格式熵天然接近 8，
	// 对它们做熵检测只会误报
	if v := CheckContent("资料.zip", enc); !v.OK {
		t.Errorf(".zip 不该因高熵被拦: %s", v.Reason)
	}
	if v := CheckContent("照片.jpg", enc); !v.OK {
		t.Errorf(".jpg 不该因高熵被拦: %s", v.Reason)
	}
}

func TestCheckContentAllowsIntactHighEntropyContainers(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	body := func(head []byte) []byte {
		b := make([]byte, 100000)
		r.Read(b)
		return append(head, b[len(head):]...)
	}
	ole := make([]byte, 0x20)
	copy(ole, "\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1")
	ole[0x1A], ole[0x1C], ole[0x1D], ole[0x1E] = 3, 0xFE, 0xFF, 9
	cases := []struct {
		name string
		head []byte
	}{
		{"加密的报表.xls", ole},                               // Excel 设了打开密码
		{"导出.xls", []byte("PK\x03\x04\x14\x00\x06\x00")}, // 其实是 xlsx
		{"总图.dwg", []byte("AC1032\x00\x00")},             // dwg 2018 数据段压缩
	}
	for _, c := range cases {
		if v := CheckContent(c.name, body(c.head)); !v.OK {
			t.Errorf("%s 文件头完好，不该被拦: %s", c.name, v.Reason)
		}
	}
	// 只撞上签名、其余字段不对的随机数据仍然要拦
	bad := make([]byte, 0x20)
	copy(bad, ole)
	bad[0x1C] = 0x00
	if v := CheckContent("报表.xls", body(bad)); v.OK {
		t.Error("OLE 头字段错误的高熵 .xls 应被拦")
	}
	if v := CheckContent("报表.xls", body([]byte("PK\x03\x04\xff\xff"))); v.OK {
		t.Error("zip 版本字段异常的高熵 .xls 应被拦")
	}
}

func TestCheckContentPassesNormalText(t *testing.T) {
	text := []byte(strings.Repeat("这是一份正常的施工说明文档，包含大量重复的中文内容。\n", 500))
	if v := CheckContent("说明.txt", text); !v.OK {
		t.Errorf("正常文本不该被拦: %s (熵 %.2f)", v.Reason, v.Entropy)
	}
}

func TestCheckContentSkipsTinySamples(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	small := make([]byte, 100)
	r.Read(small)
	// 样本太小，熵没有统计意义，不该据此拦截
	if v := CheckContent("a.txt", small); !v.OK {
		t.Errorf("过小的样本不该判定: %s", v.Reason)
	}
}

// ---------------------------------------------------------------------------
// 熔断
// ---------------------------------------------------------------------------

func TestBreakerTripsOnMassOverwrite(t *testing.T) {
	b := NewBreaker(BreakerConfig{Window: time.Minute, MaxOverwrites: 5,
		MaxSuspicious: 3, MaxDistinctDirs: 99})
	now := time.Now()
	for i := 0; i < 4; i++ {
		if trip, _ := b.Record("dev1", Event{At: now, Overwrote: true, Dir: "初审"}); trip {
			t.Fatalf("第 %d 次就熔断了，太敏感", i+1)
		}
	}
	trip, reason := b.Record("dev1", Event{At: now, Overwrote: true, Dir: "初审"})
	if !trip {
		t.Fatal("达到阈值时必须熔断")
	}
	if !strings.Contains(reason, "覆盖") {
		t.Errorf("熔断原因应说明是批量覆盖，得到 %q", reason)
	}
}

func TestBreakerTripsOnSuspicious(t *testing.T) {
	b := NewBreaker(BreakerConfig{Window: time.Minute, MaxOverwrites: 99,
		MaxSuspicious: 2, MaxDistinctDirs: 99})
	now := time.Now()
	if trip, _ := b.Record("d", Event{At: now, Suspicious: true}); trip {
		t.Fatal("第一次可疑不该熔断")
	}
	if trip, _ := b.Record("d", Event{At: now, Suspicious: true}); !trip {
		t.Fatal("第二次可疑应当熔断")
	}
}

func TestBreakerWindowExpires(t *testing.T) {
	b := NewBreaker(BreakerConfig{Window: time.Minute, MaxOverwrites: 3,
		MaxSuspicious: 9, MaxDistinctDirs: 99})
	old := time.Now().Add(-2 * time.Minute)
	for i := 0; i < 5; i++ {
		b.Record("d", Event{At: old, Overwrote: true})
	}
	// 窗口外的旧事件必须被淘汰，不该把当前这次顶成熔断
	if trip, reason := b.Record("d", Event{At: time.Now(), Overwrote: true}); trip {
		t.Errorf("窗口外的旧事件不该计入: %s", reason)
	}
}

func TestBreakerIsolatesDevices(t *testing.T) {
	b := NewBreaker(BreakerConfig{Window: time.Minute, MaxOverwrites: 2,
		MaxSuspicious: 9, MaxDistinctDirs: 99})
	now := time.Now()
	b.Record("A", Event{At: now, Overwrote: true})
	if trip, _ := b.Record("B", Event{At: now, Overwrote: true}); trip {
		t.Error("一台设备的行为不该牵连另一台")
	}
}

func TestBreakerReset(t *testing.T) {
	b := NewBreaker(BreakerConfig{Window: time.Minute, MaxOverwrites: 2,
		MaxSuspicious: 9, MaxDistinctDirs: 99})
	now := time.Now()
	b.Record("d", Event{At: now, Overwrote: true})
	b.Reset("d")
	if trip, _ := b.Record("d", Event{At: now, Overwrote: true}); trip {
		t.Error("解冻后统计应清零")
	}
}

func TestDefaultBreakerAllowsNormalWork(t *testing.T) {
	b := NewBreaker(DefaultBreakerConfig())
	now := time.Now()
	// 正常人工操作：一分钟内往 3 个分类各覆盖 3 个文件
	for _, dir := range []string{"初审", "终审", "合同存档"} {
		for i := 0; i < 3; i++ {
			if trip, reason := b.Record("dev", Event{At: now, Overwrote: true, Dir: dir}); trip {
				t.Fatalf("默认阈值把正常操作误伤了: %s", reason)
			}
		}
	}
}
