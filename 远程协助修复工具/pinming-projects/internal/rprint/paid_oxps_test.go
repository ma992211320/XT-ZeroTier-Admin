package rprint

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeZip(t *testing.T, file string, entries [][2]string) {
	t.Helper()
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for _, e := range entries {
		out, err := w.Create(e[0])
		if err != nil {
			t.Fatal(err)
		}
		_, _ = out.Write([]byte(e[1]))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func readZip(t *testing.T, file string) map[string]string {
	t.Helper()
	z, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	m := map[string]string{}
	for _, f := range z.File {
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		r.Close()
		m[f.Name] = string(b)
	}
	return m
}

const oxpsRels = `<Relationships><Relationship Target="FixedDocumentSequence.fdseq" Id="R0" Type="http://schemas.openxps.org/oxps/v1.0/fixedrepresentation" /></Relationships>`

func TestFixOXPSRewritesRootRelationship(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.xps")
	writeZip(t, file, [][2]string{{"Documents/1/Pages/1.fpage", "page"}, {"_rels/.rels", oxpsRels}, {"[Content_Types].xml", "types"}})
	if err := fixOXPSForSumatra(file); err != nil {
		t.Fatal(err)
	}
	m := readZip(t, file)
	if !strings.Contains(m["_rels/.rels"], "http://schemas.microsoft.com/xps/2005/06/fixedrepresentation") || strings.Contains(m["_rels/.rels"], "openxps") {
		t.Fatalf("根关系没改: %s", m["_rels/.rels"])
	}
	if m["Documents/1/Pages/1.fpage"] != "page" || m["[Content_Types].xml"] != "types" || len(m) != 3 {
		t.Fatalf("其它内容不该变: %v", m)
	}
}

func TestFixOXPSJoinsPieces(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.xps")
	half := len(oxpsRels) / 2
	writeZip(t, file, [][2]string{{"_rels/.rels/[1].last.piece", oxpsRels[half:]}, {"_rels/.rels/[0].piece", oxpsRels[:half]}, {"x", "y"}})
	if err := fixOXPSForSumatra(file); err != nil {
		t.Fatal(err)
	}
	m := readZip(t, file)
	if len(m) != 2 || !strings.Contains(m["_rels/.rels"], "xps/2005/06/fixedrepresentation") || m["x"] != "y" {
		t.Fatalf("分块根关系没合并改写: %v", m)
	}
}

func TestFixOXPSLeavesClassicXPS(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.xps")
	rels := strings.Replace(oxpsRels, "http://schemas.openxps.org/oxps/v1.0/", "http://schemas.microsoft.com/xps/2005/06/", 1)
	writeZip(t, file, [][2]string{{"_rels/.rels", rels}})
	before, _ := os.Stat(file)
	if err := fixOXPSForSumatra(file); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(file)
	if !after.ModTime().Equal(before.ModTime()) || readZip(t, file)["_rels/.rels"] != rels {
		t.Fatal("老式 XPS 不该改写")
	}
}
