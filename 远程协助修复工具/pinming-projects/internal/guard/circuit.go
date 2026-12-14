package guard

import (
	"fmt"
	"sync"
	"time"
)

// 熔断器：盯住「短时间内大量覆盖上传」和「连续命中可疑判定」。
//
// 为什么必须有这个：版本库按保留数 N 轮转，勒索病毒把同一个文件反复覆盖
// N 次以上，好版本就被挤出队列了——版本历史反而成了帮凶。所以熔断必须在
// 计数被冲爆之前触发，阈值要按「单位时间修改文件数」算，不能只看单个文件。

// BreakerConfig 熔断阈值。
type BreakerConfig struct {
	Window          time.Duration // 统计窗口
	MaxOverwrites   int           // 窗口内覆盖同名文件的次数上限
	MaxSuspicious   int           // 窗口内命中可疑判定的次数上限
	MaxDistinctDirs int           // 窗口内触及的不同分类目录数上限（横扫特征）
}

// DefaultBreakerConfig 默认阈值。
//
// 20 次/分钟的覆盖对正常人工操作是够用的上限（人不可能一分钟手工覆盖 20 个
// 同名文件），对勒索加密的批量回写又足够灵敏。现场误报多就调大。
func DefaultBreakerConfig() BreakerConfig {
	return BreakerConfig{
		Window:          time.Minute,
		MaxOverwrites:   20,
		MaxSuspicious:   3,
		MaxDistinctDirs: 12,
	}
}

// Event 一次上传行为的特征。
type Event struct {
	At         time.Time
	Overwrote  bool   // 是否覆盖了已有同名文件
	Suspicious bool   // 是否命中可疑判定
	Dir        string // 落点分类目录，用于识别横扫
}

// Breaker 按设备统计的熔断器。
type Breaker struct {
	mu     sync.Mutex
	cfg    BreakerConfig
	events map[string][]Event
}

// NewBreaker 建一个熔断器。
func NewBreaker(cfg BreakerConfig) *Breaker {
	if cfg.Window <= 0 {
		cfg = DefaultBreakerConfig()
	}
	return &Breaker{cfg: cfg, events: map[string][]Event{}}
}

// Record 记一次上传行为，返回是否应当熔断以及原因。
func (b *Breaker) Record(deviceID string, e Event) (trip bool, reason string) {
	if e.At.IsZero() {
		e.At = time.Now()
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	cutoff := e.At.Add(-b.cfg.Window)
	kept := b.events[deviceID][:0]
	for _, old := range b.events[deviceID] {
		if old.At.After(cutoff) {
			kept = append(kept, old)
		}
	}
	kept = append(kept, e)
	b.events[deviceID] = kept

	var overwrites, suspicious int
	dirs := map[string]bool{}
	for _, x := range kept {
		if x.Overwrote {
			overwrites++
		}
		if x.Suspicious {
			suspicious++
		}
		if x.Dir != "" {
			dirs[x.Dir] = true
		}
	}

	switch {
	case suspicious >= b.cfg.MaxSuspicious:
		return true, fmt.Sprintf("该设备 %s 内有 %d 次上传被判定为可疑内容",
			b.cfg.Window, suspicious)
	case overwrites >= b.cfg.MaxOverwrites:
		return true, fmt.Sprintf("该设备 %s 内覆盖了 %d 个已有文件，超过阈值 %d，"+
			"疑似批量加密回写", b.cfg.Window, overwrites, b.cfg.MaxOverwrites)
	case overwrites >= b.cfg.MaxOverwrites/2 && len(dirs) >= b.cfg.MaxDistinctDirs:
		return true, fmt.Sprintf("该设备 %s 内横跨 %d 个分类目录覆盖了 %d 个文件，"+
			"疑似横扫加密", b.cfg.Window, len(dirs), overwrites)
	}
	return false, ""
}

// Reset 清掉某设备的统计（管理员解冻后调用）。
func (b *Breaker) Reset(deviceID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.events, deviceID)
}
