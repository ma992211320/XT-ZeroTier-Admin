//go:build !windows

package windrag

import (
	"context"
	"fmt"
)

// Drag 非 Windows 没有资源管理器拖出。
func Drag(ctx context.Context, req Request) error {
	_ = ctx
	_ = req
	return fmt.Errorf("拖到桌面或资源管理器只在 Windows 用户端可用")
}
