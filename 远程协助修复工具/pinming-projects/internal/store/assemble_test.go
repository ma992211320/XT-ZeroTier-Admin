package store

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// 用小块数模拟：块大小仍是 ChunkSize，最后一块不满
func writeTestChunks(t *testing.T, dir string, chunks int, lastLen int) []byte {
	t.Helper()
	var all []byte
	for i := 0; i < chunks; i++ {
		n := ChunkSize
		if i == chunks-1 {
			n = lastLen
		}
		b := bytes.Repeat([]byte{byte('a' + i%26)}, n)
		if err := os.WriteFile(chunkPath(dir, i), b, 0o600); err != nil {
			t.Fatal(err)
		}
		all = append(all, b...)
	}
	return all
}

func TestAssembleChunksOnceAndDeletesChunks(t *testing.T) {
	dir := t.TempDir()
	chunks := assembleBatch + 3 // 跨一个批次
	want := writeTestChunks(t, dir, chunks, 1000)
	m := &uploadMeta{Size: int64(len(want)), Chunks: chunks}

	p, err := assembleChunks(dir, m)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < chunks; i++ {
		if fileExists(chunkPath(dir, i)) {
			t.Fatalf("块 %d 合并后应已删除", i)
		}
	}
	st1, _ := os.Stat(p)
	// 第二次调用（done 里 Commit 前那次）不再重拼
	p2, err := assembleChunks(dir, m)
	if err != nil || p2 != p {
		t.Fatalf("second call: %v %s", err, p2)
	}
	st2, _ := os.Stat(p)
	if !st2.ModTime().Equal(st1.ModTime()) {
		t.Error("第二次调用不应重写 assembled")
	}
	got, _ := os.ReadFile(p)
	if !bytes.Equal(got, want) {
		t.Fatal("合并内容不对")
	}
	if r := (&Store{}).receivedChunks(dir, chunks); len(r) != chunks {
		t.Errorf("合并完成后应视为全部收到，got %d", len(r))
	}
}

func TestAssembleChunksResumeAfterCrash(t *testing.T) {
	dir := t.TempDir()
	chunks := assembleBatch + 4
	want := writeTestChunks(t, dir, chunks, 10)
	m := &uploadMeta{Size: int64(len(want)), Chunks: chunks}

	// 模拟上次拼完第一批并删块，第二批写进去一半（块还在）后断电
	asm := filepath.Join(dir, "assembled")
	partial := want[:(assembleBatch+2)*ChunkSize+123]
	if err := os.WriteFile(asm, partial, 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < assembleBatch; i++ {
		os.Remove(chunkPath(dir, i))
	}
	if got := assembledDone(dir, chunks); got != assembleBatch {
		t.Fatalf("assembledDone = %d, want %d（还在的块之前才算落盘）", got, assembleBatch)
	}
	if r := (&Store{}).receivedChunks(dir, chunks); len(r) != chunks {
		t.Fatalf("续传时应视为全部收到，got %d", len(r))
	}
	p, err := assembleChunks(dir, m)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	if !bytes.Equal(got, want) {
		t.Fatal("续拼后内容不对")
	}
}

func TestAssembleChunksMissing(t *testing.T) {
	dir := t.TempDir()
	writeTestChunks(t, dir, 3, 5)
	os.Remove(chunkPath(dir, 1))
	_, err := assembleChunks(dir, &uploadMeta{Size: 2*ChunkSize + 5, Chunks: 3})
	if err == nil {
		t.Fatal("缺块应报错")
	}
}

func TestAssembleEmptyFile(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(chunkPath(dir, 0), nil, 0o600)
	m := &uploadMeta{Size: 0, Chunks: 1}
	for i := 0; i < 2; i++ {
		p, err := assembleChunks(dir, m)
		if err != nil {
			t.Fatal(err)
		}
		if st, _ := os.Stat(p); st.Size() != 0 {
			t.Fatal("空文件")
		}
	}
}

func TestReceivedChunksIgnoresPart(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(chunkPath(dir, 0), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(dir, "c000001.part"), []byte("x"), 0o600)
	r := (&Store{}).receivedChunks(dir, 3)
	if len(r) != 1 || r[0] != 0 {
		t.Fatalf("received = %v，写到一半的 .part 不算", r)
	}
}
