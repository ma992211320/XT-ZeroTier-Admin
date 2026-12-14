package store

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"pinming-projects/internal/winsys"
)

// 大文件合并：块按顺序追加进 assembled，每满一批先落盘再删掉这批块。
// 隔离区峰值只比文件本身多一批（64 MiB），不再是「块 + 合并文件」两倍大小。
// 可重入：done 里扫描前后各调一次只真正拼一次；中途断了下次从断点接着拼。
//
// 断点判定：块只在其内容 Sync 之后才删，所以「第一个还在的块」之前的数据一定已落盘。
// 重入时从 min(第一个还在的块, assembled 的整块数) 处截断续拼。

const assembleBatch = 16 // 每 16 块（64 MiB）Sync 一次并删块

// uploadSpaceReserve 剩余空间至少再留这么多，免得把系统盘写满。
const uploadSpaceReserve = int64(256) << 20

func chunkPath(dir string, i int) string {
	return filepath.Join(dir, fmt.Sprintf("c%06d", i))
}

// assembledDone 已合并进 assembled 且块已删除的块数。
func assembledDone(dir string, chunks int) int {
	st, err := os.Stat(filepath.Join(dir, "assembled"))
	if err != nil {
		return 0
	}
	done := int(st.Size() / ChunkSize)
	if chunks > 0 && st.Size() > int64(chunks-1)*ChunkSize {
		done = chunks // 最后一块不满也已拼进去；没拼完的话它还在，下面会截住
	}
	for i := 0; i < done && i < chunks; i++ {
		if fileExists(chunkPath(dir, i)) {
			return i
		}
	}
	if done > chunks {
		done = chunks
	}
	return done
}

// assembleChunks 把会话目录里的块拼成 assembled，返回其路径。
func assembleChunks(dir string, m *uploadMeta) (string, error) {
	assembled := filepath.Join(dir, "assembled")
	start := assembledDone(dir, m.Chunks)
	if st, err := os.Stat(assembled); err == nil && st.Size() == m.Size {
		// 已经拼完：最后一批块可能没来得及删
		allGone := true
		for i := start; i < m.Chunks; i++ {
			if fileExists(chunkPath(dir, i)) {
				allGone = false
				break
			}
		}
		if allGone {
			return assembled, nil
		}
	}

	var missing int
	for i := start; i < m.Chunks; i++ {
		if !fileExists(chunkPath(dir, i)) {
			missing++
		}
	}
	if missing > 0 {
		return "", fmt.Errorf("还差 %d 个块没收到，请继续上传", missing)
	}

	out, err := os.OpenFile(assembled, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return "", err
	}
	if err := out.Truncate(int64(start) * ChunkSize); err != nil {
		out.Close()
		return "", err
	}
	if _, err := out.Seek(int64(start)*ChunkSize, io.SeekStart); err != nil {
		out.Close()
		return "", err
	}
	flush := func(from, to int) error {
		if err := out.Sync(); err != nil {
			return err
		}
		for j := from; j < to; j++ {
			_ = os.Remove(chunkPath(dir, j))
		}
		return nil
	}
	batchFrom := start
	for i := start; i < m.Chunks; i++ {
		in, err := os.Open(chunkPath(dir, i))
		if err != nil {
			out.Close()
			return "", err
		}
		_, err = io.Copy(out, in)
		in.Close()
		if err != nil {
			out.Close()
			return "", err
		}
		if i+1-batchFrom >= assembleBatch {
			if err := flush(batchFrom, i+1); err != nil {
				out.Close()
				return "", err
			}
			batchFrom = i + 1
		}
	}
	if err := flush(batchFrom, m.Chunks); err != nil {
		out.Close()
		return "", err
	}
	st, err := out.Stat()
	closeErr := out.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if st.Size() != m.Size {
		_ = os.Remove(assembled) // 块已删，留着也拼不回来：下次从头传
		return "", ErrSizeMismatch
	}
	return assembled, nil
}

// checkUploadSpace 开始上传前看磁盘够不够：
// 隔离区所在盘要放下还没收到的部分（外加覆盖时旧文件存档），
// 落点在别的盘时那边要放下整个文件。拿不到剩余空间（非 Windows）就不拦。
func (s *Store) checkUploadSpace(name string, size int64, received int, destPath string) error {
	quarant := s.SysPath(QuarantDir)
	need := size - int64(received)*ChunkSize
	if need < 0 {
		need = 0
	}
	var old int64
	if st, err := os.Stat(destPath); err == nil && !st.IsDir() {
		old = st.Size() // 覆盖时旧文件要复制进 _系统 下的版本库
	}
	if err := checkFree(quarant, need+old, name); err != nil {
		return err
	}
	if destPath != "" && !sameVolume(quarant, destPath) {
		return checkFree(filepath.Dir(destPath), size, name)
	}
	return nil
}

func checkFree(path string, need int64, name string) error {
	for p := path; p != ""; {
		free, _, err := winsys.DiskUsage(p)
		if err == nil {
			if free < need+uploadSpaceReserve {
				return &SpaceError{Name: name, Need: need, Free: free, Volume: filepath.VolumeName(p)}
			}
			return nil
		}
		if errors.Is(err, os.ErrNotExist) || !fileExists(p) {
			parent := filepath.Dir(p)
			if parent == p {
				break
			}
			p = parent
			continue
		}
		break
	}
	return nil
}

func sameVolume(a, b string) bool {
	return strings.EqualFold(filepath.VolumeName(a), filepath.VolumeName(b))
}

// SpaceError 储存端磁盘不够放下这次上传。
type SpaceError struct {
	Name   string
	Need   int64
	Free   int64
	Volume string
}

func (e *SpaceError) Error() string {
	vol := e.Volume
	if vol == "" {
		vol = "储存端磁盘"
	}
	return fmt.Sprintf("储存端 %s 空间不足：上传「%s」还需要约 %s，当前只剩 %s，请先清理磁盘",
		vol, e.Name, humanBytes(e.Need+uploadSpaceReserve), humanBytes(e.Free))
}

func humanBytes(n int64) string {
	const gb = 1 << 30
	if n >= gb {
		return fmt.Sprintf("%.1f GB", float64(n)/gb)
	}
	return fmt.Sprintf("%d MB", n>>20)
}
