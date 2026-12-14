package rprint

import (
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// paidSampleKeep 共享端保留最近几份收费任务的 XPS，用于核对打印大小、版面问题。
const paidSampleKeep = 3

func PaidSampleDir() string { return filepath.Join(DataDir(), "samples") }

// keepPaidSample 失败不影响打印。目录在收费数据目录下，只有管理员与 SYSTEM 可读。
func keepPaidSample(file, id string) {
	dir := PaidSampleDir()
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	src, err := os.Open(file)
	if err != nil {
		return
	}
	defer src.Close()
	dst := filepath.Join(dir, time.Now().Format("20060102-150405")+"-"+id+".xps")
	out, err := os.Create(dst)
	if err != nil {
		return
	}
	_, err = io.Copy(out, src)
	if closeErr := out.Close(); err != nil || closeErr != nil {
		_ = os.Remove(dst)
		return
	}
	list, _ := filepath.Glob(filepath.Join(dir, "*.xps"))
	sort.Strings(list)
	for len(list) > paidSampleKeep {
		_ = os.Remove(list[0])
		list = list[1:]
	}
}
