//go:build !windows

package update

// WaitForPredecessor 非 Windows 上不需要等单实例锁。
func WaitForPredecessor(pid int, mutexName string) {
	_ = pid
	_ = mutexName
}
