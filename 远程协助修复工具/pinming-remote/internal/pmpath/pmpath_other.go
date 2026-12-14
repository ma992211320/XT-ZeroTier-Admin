//go:build !windows

package pmpath

// 非 Windows 只为让单元测试在 Linux/CI 上编译运行，实际部署都是 Windows。

func logicalDrives() []string { return nil }

func registryRockToolDirs() []string { return nil }

func registryLockToolDirs() []string { return nil }

func pinmingProducts() []Product { return nil }
