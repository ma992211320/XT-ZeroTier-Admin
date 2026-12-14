package rprint

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func paidFixture(t *testing.T, pages, copies int, duplex bool, change func(map[string]string)) string {
	t.Helper()
	files := map[string]string{
		"_rels/.rels":          `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="r" Type="http://schemas.microsoft.com/xps/2005/06/fixedrepresentation" Target="/seq.fdseq"/></Relationships>`,
		"seq.fdseq":            `<FixedDocumentSequence xmlns="` + xpsNS + `"><DocumentReference Source="doc.fdoc"/></FixedDocumentSequence>`,
		"_rels/seq.fdseq.rels": `<Relationships><Relationship Type="http://schemas.microsoft.com/xps/2005/06/printticket" Target="ticket.xml"/></Relationships>`,
	}
	ticket := fmt.Sprintf(`<PrintTicket><ParameterInit name="psk:JobCopiesAllDocuments"><Value>%d</Value></ParameterInit>`, copies)
	if duplex {
		ticket += `<Feature name="psk:JobDuplexAllDocumentsContiguously"><Option name="psk:TwoSidedLongEdge"/></Feature>`
	}
	files["ticket.xml"] = ticket + `</PrintTicket>`
	doc := `<FixedDocument xmlns="` + xpsNS + `">`
	for i := 0; i < pages; i++ {
		name := fmt.Sprintf("page%d.fpage", i)
		doc += `<PageContent Source="` + name + `"/>`
		files[name] = `<FixedPage xmlns="` + xpsNS + `" Width="793" Height="1122"/>`
	}
	files["doc.fdoc"] = doc + `</FixedDocument>`
	if change != nil {
		change(files)
	}
	p := filepath.Join(t.TempDir(), "print.xps")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for name, v := range files {
		w, e := z.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write([]byte(v)); e != nil {
			t.Fatal(e)
		}
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}
func TestPaidXPSCount(t *testing.T) {
	p := paidFixture(t, 2, 3, true, nil)
	pages, o, err := InspectPaidXPS(p)
	if err != nil || pages != 6 || o.Copies != 3 || o.Sides != "two-sided-long-edge" || o.Fit {
		t.Fatalf("%d %+v %v", pages, o, err)
	}
	interleaved := paidFixture(t, 2, 1, false, func(m map[string]string) {
		v := m["seq.fdseq"]
		delete(m, "seq.fdseq")
		m["seq.fdseq/[0].piece"] = v[:20]
		m["seq.fdseq/[1].last.piece"] = v[20:]
	})
	if pages, _, err := InspectPaidXPS(interleaved); err != nil || pages != 2 {
		t.Fatalf("interleaved XPS: pages=%d err=%v", pages, err)
	}
	if got := SumatraSettings(PDFOptions{Copies: 1}); got != "1x" {
		t.Fatalf("must override device default copies: %s", got)
	}
	for _, mutate := range []func(map[string]string){
		func(m map[string]string) { delete(m, "page0.fpage") },
		func(m map[string]string) {
			m["seq.fdseq"] = strings.ReplaceAll(m["seq.fdseq"], "doc.fdoc", "https://example.com/doc.fdoc")
		},
		func(m map[string]string) { m["../bad"] = "x" },
		func(m map[string]string) { m["doc.fdoc"] += `<FixedDocument/>` },
		func(m map[string]string) {
			m["ticket.xml"] = `<PrintTicket><ParameterInit name="psk:JobCopiesAllDocuments"><Value>0</Value></ParameterInit></PrintTicket>`
		},
	} {
		if _, _, err := InspectPaidXPS(paidFixture(t, 1, 1, false, mutate)); err == nil {
			t.Fatal("invalid XPS accepted")
		}
	}
}

type paidMockBill struct {
	mu                         sync.Mutex
	status                     string
	reserves, starts, finishes int
	failReserve, failFinish    bool
	gotPages                   int
}

func (b *paidMockBill) Call(op string, v any, out any) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	body := v.(map[string]any)
	switch op {
	case "reserve":
		b.reserves++
		b.gotPages = body["pages"].(int)
		if b.failReserve {
			return errors.New("余额不足")
		}
		if b.status == "" {
			b.status = "reserved"
		}
	case "start":
		b.starts++
		permit := b.status == "reserved"
		if permit {
			b.status = "submitting"
		}
		j := out.(*PaidJob)
		*j = PaidJob{Status: b.status, Permit: permit}
		return nil
	case "finish":
		b.finishes++
		if b.failFinish {
			return errors.New("结算网络中断")
		}
		if body["success"].(bool) {
			b.status = "succeeded"
		} else {
			b.status = "review"
		}
	default:
		return errors.New("unexpected call")
	}
	*out.(*PaidJob) = PaidJob{ID: strings.Repeat("a", 32), Status: b.status, Gross: "0.40"}
	return nil
}
func paidRecorder(h *Host, path string, data []byte, grant bool) *httptest.ResponseRecorder {
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	_, _ = w.Write(data)
	_ = w.Close()
	r := httptest.NewRequest(http.MethodPost, path, &gz)
	r.RemoteAddr = "127.0.0.1:12345"
	if grant {
		r.Header.Set(HeaderPaidID, strings.Repeat("a", 32))
		r.Header.Set(HeaderPaidGrant, strings.Repeat("b", 64))
	}
	rec := httptest.NewRecorder()
	h.Handler().ServeHTTP(rec, r)
	return rec
}
func TestPaidHostBilling(t *testing.T) {
	if !PaidEdition {
		t.Skip("paid build only")
	}
	p := paidFixture(t, 2, 1, true, nil)
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	b := &paidMockBill{}
	pdf := &fakePDF{}
	spool := &fakeSpool{}
	h := &Host{Spool: spool, PDF: pdf, Billing: b, TempDir: t.TempDir()}
	h.SetConfig(ShareConfig{Enabled: true, Printers: []string{"HP1020"}, Prices: map[string]PaidPrinter{"HP1020": {ID: strings.Repeat("c", 32), UnitPrice: "0.20", OwnerID: 1}}})
	for _, route := range []string{"/v1/print?printer=HP1020", "/v1/print-pdf?printer=HP1020", "/v1/paid-print?printer=HP1020"} {
		r := paidRecorder(h, route, data, false)
		if r.Code != 402 {
			t.Fatalf("bypass route %s: %d", route, r.Code)
		}
	}
	r := paidRecorder(h, "/v1/paid-print?printer=HP1020&pages=1", data, true)
	if r.Code != 200 || pdf.count() != 1 || b.gotPages != 2 {
		t.Fatalf("%d %s prints=%d actual pages=%d", r.Code, r.Body.String(), pdf.count(), b.gotPages)
	}
	r = paidRecorder(h, "/v1/paid-print?printer=HP1020", data, true)
	if r.Code != 200 || pdf.count() != 1 {
		t.Fatal("replay printed twice")
	}
	b2 := &paidMockBill{failReserve: true}
	h.Billing = b2
	if r := paidRecorder(h, "/v1/paid-print?printer=HP1020", data, true); r.Code == 200 || pdf.count() != 1 {
		t.Fatal("insufficient funds printed")
	}
	b3 := &paidMockBill{failFinish: true}
	h.Billing = b3
	r = paidRecorder(h, "/v1/paid-print?printer=HP1020", data, true)
	if r.Code != 409 || pdf.count() != 2 || b3.finishes != 3 {
		t.Fatal("lost settlement response handling")
	}
	r = paidRecorder(h, "/v1/paid-print?printer=HP1020", data, true)
	if r.Code != 409 || pdf.count() != 2 {
		t.Fatal("uncertain task was reprinted")
	}
	if spool.count("HP1020") != 0 {
		t.Fatal("raw path must never run")
	}
	var result PrintResult
	_ = json.Unmarshal(r.Body.Bytes(), &result)
	if !strings.Contains(result.Error, "核对") {
		t.Fatal(result.Error)
	}
}
