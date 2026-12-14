package meshcorecheck

import (
	"context"
	"fmt"
	"time"
)

// WaitReady keeps fail-closed startup pending until every caller-owned stage
// succeeds. A live HTTP controller alone does not establish a working tunnel.
func WaitReady(ctx context.Context, alive func() bool, fatal func() error, probe func(context.Context) error, interval time.Duration) error {
	if interval <= 0 {
		return fmt.Errorf("启动检查间隔无效")
	}
	var last error
	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("启动检查超时或取消；最后未就绪阶段：%v：%w", last, err)
		}
		if !alive() {
			return fmt.Errorf("分流内核启动后退出；最后未就绪阶段：%v", last)
		}
		if err := fatal(); err != nil {
			return err
		}
		if err := probe(ctx); err == nil {
			// Recheck process/lifecycle and fatal output after slow probes.
			if !alive() {
				return fmt.Errorf("分流内核在就绪探测期间退出")
			}
			if err = fatal(); err != nil {
				return err
			}
			if err = ctx.Err(); err != nil {
				return fmt.Errorf("就绪探测已过期：%w", err)
			}
			return nil
		} else {
			last = err
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("启动检查超时或取消；最后未就绪阶段：%v：%w", last, ctx.Err())
		case <-timer.C:
		}
	}
}
