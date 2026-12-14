package main

import (
	"errors"
	"fmt"
	"log"
	"strings"

	"pinming-projects/internal/guard"
	"pinming-projects/internal/store"
)

type startupError struct {
	stage string
	err   error
}

func (e *startupError) Error() string { return e.err.Error() }
func (e *startupError) Unwrap() error { return e.err }

func startupStage(err error, fallback string) string {
	var failure *startupError
	if errors.As(err, &failure) {
		return failure.stage
	}
	return fallback
}

// openStorageWithRepair 先正常打开。只有失败且确认已有数据库文件是
// 空 DACL 时才补权；自动重试一次，无须设置界面或用户点击重启。
func openStorageWithRepair(root string) (*store.Store, []string, error) {
	st, firstErr := store.Open(root)
	if firstErr == nil {
		return st, nil, nil
	}
	paths, repairErr := guard.RepairEmptyStorageACL(root)
	if repairErr != nil {
		return nil, paths, fmt.Errorf("项目库初始化失败: %w；空权限检查/修复未完成: %v（已修复文件: %s）", firstErr, repairErr, strings.Join(paths, "、"))
	}
	if len(paths) == 0 {
		return nil, nil, firstErr
	}
	log.Printf("启动自修复：已为 %s 补回 SYSTEM 和管理员授权，自动重试打开项目库。原始错误: %v", strings.Join(paths, "、"), firstErr)
	st, err := store.Open(root)
	if err != nil {
		return nil, paths, fmt.Errorf("空权限已修复，自动重试仍失败: %w；首次错误: %v", err, firstErr)
	}
	log.Println("启动自修复：项目库已成功重新打开")
	return st, paths, nil
}
