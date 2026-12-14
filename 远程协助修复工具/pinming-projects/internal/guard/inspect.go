package guard

import (
	"io"
	"os"
)

// SampleSize 内容检测读取的样本大小。取头部 256 KiB 足以判断熵，
// 又不会为了一个 4 GB 的文件把整盘读一遍。
const SampleSize = 256 << 10

// Inspector 上传准入检查器。
type Inspector struct {
	// ScanEnabled 关掉后跳过 Defender 扫描（现场 Defender 被第三方杀软
	// 接管、或扫描太慢时用），文件名与熵检测仍然生效。
	ScanEnabled bool
}

// InspectName 上传申请阶段的检查，只看文件名。
func (i *Inspector) InspectName(name string) Verdict { return CheckName(name) }

// InspectFile 合并落地后的完整检查：熵 + Defender。
// path 指向隔离区里合并好的文件，此时它还没进项目目录。
func (i *Inspector) InspectFile(path, name string) Verdict {
	if v := CheckName(name); !v.OK {
		return v
	}

	sample, err := readSample(path, SampleSize)
	if err != nil {
		return Verdict{Reason: "无法读取上传的文件: " + err.Error()}
	}
	if v := CheckContent(name, sample); !v.OK {
		return v
	}
	entropy := Entropy(sample)

	if i.ScanEnabled {
		if clean, note := ScanFile(path); !clean {
			return Verdict{Reason: note, Entropy: entropy}
		}
	}
	return Verdict{OK: true, Entropy: entropy}
}

func readSample(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, n)
	read, err := io.ReadFull(f, buf)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	return buf[:read], nil
}
