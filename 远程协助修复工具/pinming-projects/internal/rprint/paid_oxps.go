package rprint

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
)

// Windows 的 Microsoft XPS Document Writer v4 生成的是 OpenXPS（入口关系类型用 openxps 命名空间）。
// SumatraPDF 3.6.1 内置的 MuPDF 1.27 认不出这种入口，会把文件当成图片压缩包（CBZ），
// 打出来是缩略图和文档里的图片各一页。只把根关系里的入口类型换成老式 XPS 的写法，
// 页面内容 MuPDF 两种命名空间都认，不用动。
var (
	oxpsFixedRep = []byte("http://schemas.openxps.org/oxps/v1.0/fixedrepresentation")
	xpsFixedRep  = []byte("http://schemas.microsoft.com/xps/2005/06/fixedrepresentation")
	rootRelPiece = regexp.MustCompile(`^_rels/\.rels/\[([0-9]+)\](\.last)?\.piece$`)
)

// fixOXPSForSumatra 原地改写 XPS 的根关系，不需要改时什么都不做；出错时原文件保持不变。
func fixOXPSForSumatra(file string) error {
	z, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer z.Close()

	// 根关系可能是整块，也可能是 OPC 分块（[0].piece … [n].last.piece）
	var whole *zip.File
	pieces := map[int]*zip.File{}
	for _, f := range z.File {
		if f.Name == "_rels/.rels" {
			whole = f
		} else if m := rootRelPiece.FindStringSubmatch(f.Name); m != nil {
			i, _ := strconv.Atoi(m[1])
			pieces[i] = f
		}
	}
	parts := []*zip.File{}
	if whole != nil {
		parts = append(parts, whole)
	} else {
		idx := make([]int, 0, len(pieces))
		for i := range pieces {
			idx = append(idx, i)
		}
		sort.Ints(idx)
		for _, i := range idx {
			parts = append(parts, pieces[i])
		}
	}
	if len(parts) == 0 {
		return nil
	}
	var rels bytes.Buffer
	for _, f := range parts {
		if f.UncompressedSize64 > 1<<20 {
			return errors.New("XPS 根关系过大")
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		_, err = io.Copy(&rels, io.LimitReader(r, 1<<20))
		r.Close()
		if err != nil {
			return err
		}
	}
	if !bytes.Contains(rels.Bytes(), oxpsFixedRep) {
		return nil
	}
	fixed := bytes.ReplaceAll(rels.Bytes(), oxpsFixedRep, xpsFixedRep)

	tmp, err := os.CreateTemp(filepath.Dir(file), "oxps-*.xps")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	w := zip.NewWriter(tmp)
	wroteRels := false
	for _, f := range z.File {
		if f == whole || rootRelPiece.MatchString(f.Name) {
			if wroteRels {
				continue
			}
			wroteRels = true
			out, err := w.Create("_rels/.rels")
			if err == nil {
				_, err = out.Write(fixed)
			}
			if err != nil {
				tmp.Close()
				return err
			}
			continue
		}
		if err := w.Copy(f); err != nil {
			tmp.Close()
			return err
		}
	}
	if err := w.Close(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	z.Close()
	return os.Rename(tmpName, file)
}
