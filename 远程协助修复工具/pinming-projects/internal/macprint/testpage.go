package macprint

import (
	"bytes"
	"fmt"
	"strings"
	"time"
)

// TestPagePDF 一页 A4 测试页。只用 PDF 内置的 Helvetica，所以只写英文和数字。
func TestPagePDF(machine string, at time.Time) []byte {
	esc := func(s string) string {
		var b strings.Builder
		for _, r := range s {
			switch {
			case r == '(' || r == ')' || r == '\\':
				b.WriteByte('\\')
				b.WriteRune(r)
			case r >= 32 && r < 127:
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	lines := []struct {
		size, y int
		text    string
	}{
		{28, 760, "XT Remote Print - Test Page"},
		{14, 715, "If you can read this page, printing from this Mac works."},
		{12, 680, "From: " + esc(machine)},
		{12, 660, "Time: " + at.Format("2006-01-02 15:04:05")},
		{12, 640, "Mode: PDF (printed with the office computer's driver)"},
	}
	var content bytes.Buffer
	content.WriteString("0.15 0.35 0.85 rg 56 740 483 3 re f 0 g\n")
	for _, l := range lines {
		fmt.Fprintf(&content, "BT /F1 %d Tf 56 %d Td (%s) Tj ET\n", l.size, l.y, l.text)
	}
	// 一圈边框，方便看有没有被裁切
	content.WriteString("0.5 w 28 28 539 786 re S\n")

	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", content.Len(), content.String()),
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}
