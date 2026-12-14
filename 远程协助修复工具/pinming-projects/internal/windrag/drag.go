package windrag

import (
	"context"
	"io"
)

// OpenFunc 按文件 ID 打开下载流。size 未知时可以返回 -1。
type OpenFunc func(ctx context.Context, fileID string) (io.ReadCloser, int64, error)

// ProgressFunc 拖出过程中的进度。state 与传输队列相同。
type ProgressFunc func(id, name string, done, total int64, state, msg string)

// Request 一次拖出。
type Request struct {
	Items        []Item
	Open         OpenFunc
	OnProgress   ProgressFunc
	AttachCancel func(id string, cancel context.CancelFunc)
	DetachCancel func(id string)
}
