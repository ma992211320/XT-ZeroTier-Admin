package rprint

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const maxPaidBytes = 512 << 20
const xpsNS = "http://schemas.microsoft.com/xps/2005/06"
const oxpsNS = "http://schemas.openxps.org/oxps/v1.0"

type xpsNode struct {
	XMLName  xml.Name
	Attr     []xml.Attr `xml:",any,attr"`
	Text     string     `xml:",chardata"`
	Children []xpsNode  `xml:",any"`
}

func (n xpsNode) attr(name string) string {
	for _, a := range n.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}
func (n xpsNode) localName() string {
	v := n.attr("name")
	if i := strings.IndexByte(v, ':'); i >= 0 {
		return v[i+1:]
	}
	return v
}

type xpsReader struct {
	files     map[string]*zip.File
	pieces    map[string][]*zip.File
	readBytes int64
}

func validHex(v string, n int) bool {
	if len(v) != n {
		return false
	}
	for _, c := range v {
		if !(c >= 'a' && c <= 'f' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
func xpsPart(base, ref string) (string, error) {
	u, err := url.Parse(ref)
	if err != nil || u.IsAbs() || u.Host != "" || u.RawQuery != "" || u.Fragment != "" || strings.Contains(ref, "\\") {
		return "", errors.New("XPS 引用了外部或非法资源")
	}
	s, err := url.PathUnescape(u.Path)
	if err != nil || s == "" || strings.Contains(s, "\\") || strings.Contains(s, "\x00") {
		return "", errors.New("XPS 资源地址无效")
	}
	if strings.HasPrefix(s, "/") {
		return strings.TrimPrefix(path.Clean(s), "/"), nil
	}
	p := path.Clean(path.Join(path.Dir(base), s))
	if p == ".." || strings.HasPrefix(p, "../") {
		return "", errors.New("XPS 资源越界")
	}
	return p, nil
}
func (x *xpsReader) read(p string) (*xpsNode, error) {
	files := x.pieces[p]
	if len(files) == 0 {
		if f := x.files[p]; f != nil {
			files = []*zip.File{f}
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("XPS 缺少 %s", p)
	}
	var content bytes.Buffer
	for _, f := range files {
		if f.UncompressedSize64 > 32<<20 {
			return nil, errors.New("XPS 页面过大")
		}
		x.readBytes += int64(f.UncompressedSize64)
		if x.readBytes > maxPaidBytes {
			return nil, errors.New("XPS 展开内容过大")
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		_, err = io.Copy(&content, io.LimitReader(r, int64((32<<20)+1-content.Len())))
		closeErr := r.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
		if content.Len() > 32<<20 {
			return nil, errors.New("XPS 页面过大")
		}
	}
	d := xml.NewDecoder(bytes.NewReader(content.Bytes()))
	var n xpsNode
	if err := d.Decode(&n); err != nil {
		return nil, fmt.Errorf("XPS XML 无效: %w", err)
	}
	// XML 不允许第二个根或额外内容，也不允许 DTD/实体扩展。
	for {
		t, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, e
		}
		switch v := t.(type) {
		case xml.CharData:
			if strings.TrimSpace(string(v)) != "" {
				return nil, errors.New("XPS XML 尾部无效")
			}
		case xml.Comment:
		default:
			return nil, errors.New("XPS XML 有多个根或非法声明")
		}
	}
	return &n, nil
}
func isXPS(n *xpsNode, root string) bool {
	return n.XMLName.Local == root && (n.XMLName.Space == xpsNS || n.XMLName.Space == oxpsNS)
}
func (x *xpsReader) relationships(p string) ([]xpsNode, error) {
	rp := "_rels/.rels"
	if p != "" {
		rp = path.Join(path.Dir(p), "_rels", path.Base(p)+".rels")
	}
	if x.files[rp] == nil && len(x.pieces[rp]) == 0 {
		return nil, nil
	}
	n, err := x.read(rp)
	if err != nil {
		return nil, err
	}
	if n.XMLName.Local != "Relationships" {
		return nil, errors.New("XPS 关系文件无效")
	}
	return n.Children, nil
}
func (x *xpsReader) ticket(part string, opts *PDFOptions) error {
	rels, err := x.relationships(part)
	if err != nil {
		return err
	}
	for _, r := range rels {
		if !strings.HasSuffix(r.attr("Type"), "/printticket") {
			continue
		}
		if r.attr("TargetMode") == "External" {
			return errors.New("XPS 打印选项不可使用外部资源")
		}
		p, err := xpsPart(part, r.attr("Target"))
		if err != nil {
			return err
		}
		n, err := x.read(p)
		if err != nil {
			return err
		}
		var walk func(xpsNode) error
		walk = func(n xpsNode) error {
			name := n.localName()
			if n.XMLName.Local == "ParameterInit" && (name == "JobCopiesAllDocuments" || name == "DocumentCopiesAllPages") {
				for _, v := range n.Children {
					if v.XMLName.Local == "Value" {
						copies, e := strconv.Atoi(strings.TrimSpace(v.Text))
						if e != nil || copies < 1 || copies > 999 {
							return errors.New("XPS 打印份数无效")
						}
						if name == "DocumentCopiesAllPages" && copies != 1 {
							return errors.New("请在应用的打印窗口设置整份份数，不支持分文档的不同份数")
						}
						if name == "JobCopiesAllDocuments" {
							opts.Copies = copies
						}
					}
				}
			}
			if n.XMLName.Local == "Feature" && name == "PageMediaSize" {
				for _, v := range n.Children {
					if v.XMLName.Local == "Option" {
						media := map[string]string{"ISOA3": "A3", "ISOA4": "A4", "ISOA5": "A5", "NorthAmericaLetter": "Letter", "NorthAmericaLegal": "Legal"}[v.localName()]
						if media != "" {
							opts.Media = media
						}
					}
				}
			}
			if n.XMLName.Local == "Feature" && name == "PageOutputColor" {
				for _, v := range n.Children {
					if v.XMLName.Local == "Option" {
						switch v.localName() {
						case "Color":
							opts.Color = "color"
						case "Monochrome", "Grayscale":
							opts.Color = "monochrome"
						}
					}
				}
			}
			if n.XMLName.Local == "Feature" && name == "JobDuplexAllDocumentsContiguously" {
				for _, v := range n.Children {
					if v.XMLName.Local == "Option" {
						switch v.localName() {
						case "OneSided":
							opts.Sides = "one-sided"
						case "TwoSidedLongEdge":
							opts.Sides = "two-sided-long-edge"
						case "TwoSidedShortEdge":
							opts.Sides = "two-sided-short-edge"
						}
					}
				}
			}
			for _, v := range n.Children {
				if err := walk(v); err != nil {
					return err
				}
			}
			return nil
		}
		if err := walk(*n); err != nil {
			return err
		}
	}
	return nil
}

// InspectPaidXPS 从实际文档页引用计数，同一份 XPS 供计数与渲染。双面不减少计费页数。
// 只接收统一驱动生成的 XPS，不猜测任意 RAW/PCL 数据的页数。
func InspectPaidXPS(file string) (int, PDFOptions, error) {
	opts := PDFOptions{Copies: 1, Sides: "one-sided"}
	z, err := zip.OpenReader(file)
	if err != nil {
		return 0, opts, errors.New("收费任务必须由收费版专用打印队列生成（XPS）")
	}
	defer z.Close()
	x := &xpsReader{files: map[string]*zip.File{}, pieces: map[string][]*zip.File{}}
	var expanded uint64
	if len(z.File) > 50000 {
		return 0, opts, errors.New("XPS 文件条目过多")
	}
	for _, f := range z.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if f.Name != path.Clean(f.Name) || strings.HasPrefix(f.Name, "/") || strings.HasPrefix(f.Name, "../") || strings.ContainsAny(f.Name, "\\\x00") || x.files[f.Name] != nil {
			return 0, opts, errors.New("XPS 资源路径重复或无效")
		}
		if f.UncompressedSize64 > maxPaidBytes || expanded > maxPaidBytes-f.UncompressedSize64 {
			return 0, opts, errors.New("XPS 展开内容超过 512 MB")
		}
		expanded += f.UncompressedSize64
		x.files[f.Name] = f
	}
	// XPS 到端口时可使用 OPC interleaved pieces，顺序和末块必须完整。
	piecePattern := regexp.MustCompile(`^\[([0-9]+)\](\.last)?\.piece$`)
	grouped := map[string][]*zip.File{}
	for name, f := range x.files {
		if piecePattern.MatchString(path.Base(name)) {
			part := path.Dir(name)
			grouped[part] = append(grouped[part], f)
		}
	}
	for part, list := range grouped {
		if x.files[part] != nil {
			return 0, opts, errors.New("XPS 资源同时包含完整内容和分块")
		}
		sort.Slice(list, func(i, j int) bool {
			a := piecePattern.FindStringSubmatch(path.Base(list[i].Name))
			b := piecePattern.FindStringSubmatch(path.Base(list[j].Name))
			ai, _ := strconv.Atoi(a[1])
			bi, _ := strconv.Atoi(b[1])
			return ai < bi
		})
		for i, f := range list {
			match := piecePattern.FindStringSubmatch(path.Base(f.Name))
			index, e := strconv.Atoi(match[1])
			if e != nil || index != i || (match[2] != "") != (i == len(list)-1) {
				return 0, opts, errors.New("XPS 资源分块不完整")
			}
		}
		x.pieces[part] = list
	}
	rels, err := x.relationships("")
	if err != nil {
		return 0, opts, err
	}
	seq := ""
	for _, r := range rels {
		if strings.HasSuffix(r.attr("Type"), "/fixedrepresentation") {
			if seq != "" || r.attr("TargetMode") == "External" {
				return 0, opts, errors.New("XPS 文档入口无效")
			}
			seq, err = xpsPart("", r.attr("Target"))
			if err != nil {
				return 0, opts, err
			}
		}
	}
	if seq == "" {
		return 0, opts, errors.New("缺少 XPS 文档入口")
	}
	s, err := x.read(seq)
	if err != nil {
		return 0, opts, err
	}
	if !isXPS(s, "FixedDocumentSequence") {
		return 0, opts, errors.New("XPS 文档序列无效")
	}
	if err := x.ticket(seq, &opts); err != nil {
		return 0, opts, err
	}
	pages := 0
	var rendering PDFOptions
	for _, dr := range s.Children {
		if dr.XMLName.Local != "DocumentReference" {
			return 0, opts, errors.New("XPS 文档序列包含不支持的元素")
		}
		dp, err := xpsPart(seq, dr.attr("Source"))
		if err != nil {
			return 0, opts, err
		}
		d, err := x.read(dp)
		if err != nil {
			return 0, opts, err
		}
		if !isXPS(d, "FixedDocument") {
			return 0, opts, errors.New("XPS 文档结构无效")
		}
		documentOptions := opts
		if err := x.ticket(dp, &documentOptions); err != nil {
			return 0, opts, err
		}
		for _, pr := range d.Children {
			if pr.XMLName.Local != "PageContent" {
				return 0, opts, errors.New("XPS 文档包含不支持的元素")
			}
			pp, err := xpsPart(dp, pr.attr("Source"))
			if err != nil {
				return 0, opts, err
			}
			p, err := x.read(pp)
			if err != nil {
				return 0, opts, err
			}
			if !isXPS(p, "FixedPage") {
				return 0, opts, errors.New("XPS 页面无效")
			}
			pageOptions := documentOptions
			if err := x.ticket(pp, &pageOptions); err != nil {
				return 0, opts, err
			}
			if pages == 0 {
				rendering = pageOptions
			} else {
				if pageOptions.Media != rendering.Media || pageOptions.Sides != rendering.Sides || pageOptions.Copies != rendering.Copies {
					return 0, opts, errors.New("一份收费任务暂不支持不同纸张、份数或单双面设置，请分开打印")
				}
				if pageOptions.Color == "color" {
					rendering.Color = "color"
				}
			}
			pages++
			if pages > 10000 {
				return 0, opts, errors.New("单份打印超过 10000 页")
			}
		}
	}
	opts = rendering
	if pages < 1 || pages*opts.Copies > 10000 {
		return 0, opts, errors.New("单份打印须为 1～10000 页（含份数）")
	}
	return pages * opts.Copies, opts, nil
}
