package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDatabaseChinesePath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "项目库 空格 #百分%")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
}

// TestExistingDatabaseReadOnly 仅在排障时显式指定路径；不建库、不改 pragma。
func TestExistingDatabaseReadOnly(t *testing.T) {
	path := os.Getenv("XT_STORAGE_DIAG_DB")
	if path == "" {
		t.Skip("未指定现场数据库")
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		file := path + suffix
		f, err := os.OpenFile(file, os.O_RDWR, 0)
		if err != nil {
			t.Logf("原生文件打开 %s: %v", file, err)
		} else {
			_ = f.Close()
			t.Logf("原生文件打开 %s: 成功（未写入）", file)
		}
	}
	parts := strings.Split(filepath.ToSlash(path), "/")
	for i, part := range parts {
		parts[i] = escapeDSNSeg(part)
	}
	dsns := []string{"file:" + strings.Join(parts, "/") + "?mode=ro", "file:///" + strings.Join(parts, "/") + "?mode=ro"}
	// 明确记录运行身份和 URI 形式，不记录数据库内容。
	t.Logf("USER=%s TEMP=%s", os.Getenv("USERNAME"), os.TempDir())
	for _, dsn := range dsns {
		db, err := sql.Open("sqlite", dsn)
		if err != nil {
			t.Logf("SQLite 只读连接 %s: %v", dsn, err)
			continue
		}
		err = db.Ping()
		_ = db.Close()
		t.Logf("SQLite 只读打开 %s: %v", dsn, err)
	}
}

func TestDatabaseOpenErrorIncludesNativeFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "不存在", DBFile)
	// 单独打开缺少父目录的数据库，获得真实 SQLite CANTOPEN。
	dsn, err := sqliteDSN(path)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	err = db.Ping()
	if err == nil {
		t.Fatal("缺少数据库父目录应打开失败")
	}
	detailed := databaseOpenError(path, err)
	if !errors.Is(detailed, err) || !strings.Contains(detailed.Error(), path) || !strings.Contains(detailed.Error(), "数据库目录写入") {
		t.Fatalf("未保留原始错误与原生目录错误: %v", detailed)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("诊断不应创建数据库: %v", err)
	}
}
