package windrag

import "sync"

// live 把交给 Explorer 的 COM 对象钉在 Go 堆上，避免 GC 后回调踩空指针。
var (
	liveMu sync.Mutex
	live   = map[uintptr]any{}
)

func pin(p uintptr, obj any) {
	if p == 0 || obj == nil {
		return
	}
	liveMu.Lock()
	live[p] = obj
	liveMu.Unlock()
}

func unpin(p uintptr) {
	if p == 0 {
		return
	}
	liveMu.Lock()
	delete(live, p)
	liveMu.Unlock()
}

func liveHas(p uintptr) bool {
	liveMu.Lock()
	defer liveMu.Unlock()
	_, ok := live[p]
	return ok
}

func liveCount() int {
	liveMu.Lock()
	defer liveMu.Unlock()
	return len(live)
}
