//go:build windows

package rprint

import (
	"fmt"
	"unsafe"
)

// 作业号与提交时间共同作为重试键。文档相同的两次主动打印仍然是两笔任务。
func CurrentPaidJobIdentity(printer string) string {
	h, err := openPrinter(printer)
	if err != nil {
		return ""
	}
	defer procClosePrinter.Call(uintptr(h))
	var needed, returned uint32
	procEnumJobs.Call(uintptr(h), 0, 64, 1, 0, 0, uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&returned)))
	if needed == 0 || needed > 16<<20 {
		return ""
	}
	buf := make([]byte, needed)
	r, _, _ := procEnumJobs.Call(uintptr(h), 0, 64, 1, uintptr(unsafe.Pointer(&buf[0])), uintptr(needed), uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&returned)))
	if r == 0 {
		return ""
	}
	for i := uint32(0); i < returned; i++ {
		j := (*jobInfo1)(unsafe.Pointer(&buf[uintptr(i)*unsafe.Sizeof(jobInfo1{})]))
		if j.Status&jobStatusPrinting != 0 {
			return fmt.Sprintf("%d-%04d%02d%02d%02d%02d%02d%03d", j.JobID, j.Submitted.Year, j.Submitted.Month, j.Submitted.Day, j.Submitted.Hour, j.Submitted.Minute, j.Submitted.Second, j.Submitted.Milliseconds)
		}
	}
	return ""
}
