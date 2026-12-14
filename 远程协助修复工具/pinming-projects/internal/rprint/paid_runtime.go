package rprint

import (
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"pinming-projects/internal/panel"
	"strconv"
	"strings"
	"time"
)

const HeaderPaidID = "X-XTPrint-Billing-ID"
const HeaderPaidGrant = "X-XTPrint-Grant"

type PaidBilling interface{ Call(string, any, any) error }
type paidPanel struct{ token string }

func (p paidPanel) Call(op string, body any, out any) error {
	return panel.New("").PrintCall(p.token, op, body, out)
}
func paidClient() (PaidBilling, error) {
	s, err := LoadPaidSession()
	if err != nil {
		return nil, err
	}
	return paidPanel{token: s.Token}, nil
}

type PaidJob struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Grant  string `json:"grant"`
	Pages  int    `json:"pages"`
	Gross  string `json:"gross"`
	Permit bool   `json:"permit"`
}

func paidError(status string) error {
	if status == "refunded" {
		return errors.New("此任务已退款，不会再次打印；需要打印请重新提交一份新任务")
	}
	return errors.New("此打印任务已扣款，提交结果待核对；不会自动重打，请联系共享方或管理员核对")
}
func (h *Host) handlePaidPrint(w http.ResponseWriter, r *http.Request) {
	if !PaidEdition {
		writeJSON(w, 404, PrintResult{Error: "此版本不提供收费打印"})
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	id, grant := r.Header.Get(HeaderPaidID), r.Header.Get(HeaderPaidGrant)
	if !validHex(id, 32) || !validHex(grant, 64) {
		writeJSON(w, 402, PrintResult{Error: "必须登录并取得打印付费授权"})
		return
	}
	if h.PDF == nil {
		writeJSON(w, 503, PrintResult{Error: "缺少打印渲染组件，请使用收费版完整安装包"})
		return
	}
	billing := h.Billing
	if billing == nil {
		var err error
		billing, err = paidClient()
		if err != nil {
			writeJSON(w, 401, PrintResult{Error: "共享端尚未登录收款账户"})
			return
		}
	}
	cfg := h.config()
	quote, ok := cfg.Prices[r.URL.Query().Get("printer")]
	if !ok || quote.ID == "" {
		writeJSON(w, 402, PrintResult{Error: "共享端尚未设置收费单价"})
		return
	}
	h.active.Add(1)
	defer h.active.Add(-1)
	r.Body = http.MaxBytesReader(w, r.Body, maxPaidBytes+1<<20)
	j, cleanup := h.receiveJob(w, r, ".xps")
	if j == nil {
		return
	}
	defer cleanup()
	j.rec.BillingID = id
	if j.rec.Bytes > maxPaidBytes {
		h.finishJob(w, j, 413, "单份收费打印不能超过 512 MB", 0)
		return
	}
	pages, opts, err := InspectPaidXPS(j.f.Name())
	if err != nil {
		h.finishJob(w, j, 400, err.Error(), 0)
		return
	}
	if requested := r.URL.Query().Get("sides"); requested != "" {
		side := NormalizeSides(requested)
		if side == "" {
			h.finishJob(w, j, 400, "双面设置无效", 0)
			return
		}
		opts.Sides = side
	}
	if opts.Sides != "one-sided" {
		caps := h.PDF.Caps(j.p.Name)
		if caps == nil || !caps.Duplex {
			h.finishJob(w, j, 400, "此打印机不支持自动双面，请选择单面", 0)
			return
		}
	}
	if _, err = j.f.Seek(0, io.SeekStart); err != nil {
		h.finishJob(w, j, 500, "无法读取打印数据", 0)
		return
	}
	sum := sha256.New()
	if _, err = io.Copy(sum, j.f); err != nil {
		h.finishJob(w, j, 500, "无法校验打印数据", 0)
		return
	}
	digest := hex.EncodeToString(sum.Sum(nil))
	j.rec.Pages = pages
	var bill PaidJob
	if err = billing.Call("reserve", map[string]any{"id": id, "grant": grant, "printer_id": quote.ID, "digest": digest, "pages": pages}, &bill); err != nil {
		h.finishJob(w, j, 402, err.Error(), 0)
		return
	}
	j.rec.Amount = bill.Gross
	if bill.Status == "succeeded" {
		h.finishJob(w, j, 0, "", 0)
		return
	}
	if bill.Status != "reserved" {
		h.finishJob(w, j, 409, paidError(bill.Status).Error(), 0)
		return
	}
	// 平台原子发放一次提交许可。进程崩溃、HTTP 响应丢失时保持待核对，不重新打印。
	if err = billing.Call("start", map[string]any{"id": id}, &bill); err != nil {
		h.finishJob(w, j, 409, "无法确认提交许可，请管理员核对任务 "+id, 0)
		return
	}
	if !bill.Permit {
		h.finishJob(w, j, 409, paidError(bill.Status).Error(), 0)
		return
	}
	_ = j.f.Close()
	keepPaidSample(j.f.Name(), id)
	// 改不了就按原样打印，MuPDF 新版本本来就认 OpenXPS
	_ = fixOXPSForSumatra(j.f.Name())
	title := j.doc + " [" + id + "]"
	printErr := h.PDF.PrintPDF(j.p.Name, title, j.f.Name(), opts)
	var settleErr error
	for i := 0; i < 3; i++ {
		settleErr = billing.Call("finish", map[string]any{"id": id, "success": printErr == nil}, &bill)
		if settleErr == nil {
			break
		}
	}
	if printErr != nil {
		h.finishJob(w, j, 409, "打印提交异常，费用待核对，请勿重复提交: "+printErr.Error(), 0)
		return
	}
	if settleErr != nil {
		h.finishJob(w, j, 409, "已提交打印队列，但结算结果待核对，任务 "+id, 0)
		return
	}
	h.finishJob(w, j, 0, "", 0)
}
func (f *Forwarder) handlePaid(local net.Conn) {
	start := time.Now()
	rec := JobRecord{Dir: "out", Printer: f.R.LocalName, Peer: f.R.HostName}
	finish := func(err error) {
		rec.Millis = time.Since(start).Milliseconds()
		rec.OK = err == nil
		if err != nil {
			rec.Error = err.Error()
			abort(local)
		} else {
			_ = local.Close()
		}
		f.Log.Add(rec)
	}
	if f.R.Paid == nil {
		finish(errors.New("收费版只允许添加收费打印机，请重新添加"))
		return
	}
	br := bufio.NewReaderSize(&idleReader{c: local}, 256*1024)
	if _, err := br.Peek(1); err != nil {
		_ = local.Close()
		return
	}
	identity := CurrentPaidJobIdentity(f.R.QueueName())
	if f.JobIdentity != nil {
		identity = f.JobIdentity(f.R.QueueName())
	}
	if identity == "" {
		finish(errors.New("无法确认系统打印任务编号，已阻止打印，请检查打印队列后重试"))
		return
	}
	if f.Spool != nil {
		rec.Doc, _ = f.Spool.CurrentDoc(f.R.QueueName())
	}
	if strings.TrimSpace(rec.Doc) == "" {
		rec.Doc = "远程打印"
	}
	billing := f.Billing
	if billing == nil {
		var err error
		billing, err = paidClient()
		if err != nil {
			finish(err)
			return
		}
	}
	if err := os.MkdirAll(DataDir(), 0700); err != nil {
		finish(err)
		return
	}
	tmp, err := os.CreateTemp(DataDir(), "out-*.xps")
	if err != nil {
		finish(err)
		return
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, hash), io.LimitReader(br, maxPaidBytes+1))
	rec.Bytes = n
	if err != nil || n == 0 || n > maxPaidBytes {
		finish(errors.New("收费打印数据为空、中断或超过 512 MB"))
		return
	}
	pages, xpsOpts, err := InspectPaidXPS(tmp.Name())
	if err != nil {
		finish(err)
		return
	}
	rec.Pages = pages
	digest := hex.EncodeToString(hash.Sum(nil))
	install, err := PaidInstallID()
	if err != nil {
		finish(err)
		return
	}
	reqKey := sha256.Sum256([]byte(install + "\x00" + f.R.ID + "\x00" + identity + "\x00" + digest))
	var bill PaidJob
	err = billing.Call("authorize", map[string]any{"printer_id": f.R.Paid.ID, "unit_price": f.R.Paid.UnitPrice, "request_id": hex.EncodeToString(reqKey[:]), "digest": digest, "pages": pages, "copies": xpsOpts.Copies, "document_name": rec.Doc}, &bill)
	if err != nil {
		finish(err)
		return
	}
	rec.BillingID = bill.ID
	rec.Amount = bill.Gross
	if bill.Status == "succeeded" {
		finish(nil)
		return
	}
	if bill.Status != "authorized" {
		finish(paidError(bill.Status))
		return
	}
	if !validHex(bill.Grant, 64) || !validHex(bill.ID, 32) {
		finish(errors.New("平台返回的打印授权无效"))
		return
	}
	if _, err = tmp.Seek(0, io.SeekStart); err != nil {
		finish(err)
		return
	}
	conn, addr, err := f.dialHost()
	if err != nil {
		finish(fmt.Errorf("连不上共享端: %w", err))
		return
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(12 * time.Minute))
	gzFile, err := os.CreateTemp(DataDir(), "wire-*.gz")
	if err != nil {
		finish(err)
		return
	}
	defer os.Remove(gzFile.Name())
	defer gzFile.Close()
	gz := gzip.NewWriter(gzFile)
	_, err = io.Copy(gz, tmp)
	if err == nil {
		err = gz.Close()
	}
	if err != nil {
		finish(err)
		return
	}
	sz, err := gzFile.Seek(0, io.SeekCurrent)
	if err != nil {
		finish(err)
		return
	}
	rec.Wire = sz
	_, err = gzFile.Seek(0, io.SeekStart)
	if err != nil {
		finish(err)
		return
	}
	q := url.Values{"printer": {f.R.Printer}, "doc": {rec.Doc}, "from": {f.From}}
	if f.R.PaidSides != "" {
		q.Set("sides", f.R.PaidSides)
	}
	req, err := http.NewRequest(http.MethodPost, HostURL(addr, f.R.Port, "/v1/paid-print?"+q.Encode()), gzFile)
	if err != nil {
		finish(err)
		return
	}
	req.ContentLength = sz
	req.Header.Set(HeaderKey, f.R.Key)
	req.Header.Set(HeaderPaidID, bill.ID)
	req.Header.Set(HeaderPaidGrant, bill.Grant)
	req.Header.Set("Content-Type", "application/gzip")
	// 使用已选好的 ZeroTier/局域网连接，绝不把面板登录令牌发给共享端。
	if err = req.Write(conn); err != nil {
		finish(err)
		return
	}
	response, err := http.ReadResponse(bufio.NewReader(conn), req)
	if err != nil {
		finish(fmt.Errorf("共享端结果不确定，请在打印收支中核对: %w", err))
		return
	}
	defer response.Body.Close()
	var result PrintResult
	if json.NewDecoder(io.LimitReader(response.Body, 16384)).Decode(&result) != nil {
		finish(errors.New("共享端返回无效结果，请核对打印收支"))
		return
	}
	if !result.OK {
		if result.Error == "" {
			result.Error = "收费打印失败，HTTP " + strconv.Itoa(response.StatusCode)
		}
		finish(errors.New(result.Error))
		return
	}
	finish(nil)
}
