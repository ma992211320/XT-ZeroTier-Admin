//go:build !windows

package rprint

// NewPDFPrinter 非 Windows 平台不当共享端，不支持 PDF 模式。
func NewPDFPrinter() PDFPrinter { return nil }
