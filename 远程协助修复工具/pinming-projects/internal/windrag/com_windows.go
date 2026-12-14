//go:build windows

package windrag

import (
	"context"
	"io"
	"log"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func protect(name string, fn func() uintptr) (hr uintptr) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("windrag %s: %v", name, rec)
			hr = eFail
		}
	}()
	return fn()
}

type iUnknownVtbl struct {
	queryInterface, addRef, release uintptr
}

type iDataObjectVtbl struct {
	iUnknownVtbl
	getData, getDataHere, queryGetData, getCanonical, setData uintptr
	enumFormatEtc, dAdvise, dUnadvise, enumDAdvise            uintptr
}

type iDropSourceVtbl struct {
	iUnknownVtbl
	queryContinue, giveFeedback uintptr
}

type iEnumVtbl struct {
	iUnknownVtbl
	next, skip, reset, clone uintptr
}

type iAsyncVtbl struct {
	iUnknownVtbl
	setAsync, getAsync, startOp, inOp, endOp uintptr
}

type iStreamVtbl struct {
	iUnknownVtbl
	read, write                           uintptr
	seek, setSize, copyTo, commit, revert uintptr
	lockRegion, unlockRegion, stat, clone uintptr
}

type formatetc struct {
	cfFormat uint16
	_        [6]byte
	ptd      uintptr
	aspect   uint32
	lindex   int32
	tymed    uint32
	_        uint32
}

type stgmedium struct {
	tymed         uint32
	_             uint32
	data          uintptr
	unkForRelease uintptr
}

type statstg struct {
	pwcsName            *uint16
	typ                 uint32
	_                   uint32
	cbSize              uint64
	mtime, ctime, atime uint64
	grfMode             uint32
	grfLocks            uint32
	clsid               [16]byte
	grfStateBits        uint32
	reserved            uint32
}

var (
	dataVtbl   iDataObjectVtbl
	dropVtbl   iDropSourceVtbl
	enumVtbl   iEnumVtbl
	asyncVtbl  iAsyncVtbl
	streamVtbl iStreamVtbl
)

func initVtables() {
	dataVtbl = iDataObjectVtbl{
		iUnknownVtbl: iUnknownVtbl{
			queryInterface: syscall.NewCallback(dataQI),
			addRef:         syscall.NewCallback(dataAddRef),
			release:        syscall.NewCallback(dataRelease),
		},
		getData:       syscall.NewCallback(dataGetData),
		getDataHere:   syscall.NewCallback(dataGetDataHere),
		queryGetData:  syscall.NewCallback(dataQueryGetData),
		getCanonical:  syscall.NewCallback(dataCanonical),
		setData:       syscall.NewCallback(dataSetData),
		enumFormatEtc: syscall.NewCallback(dataEnum),
		dAdvise:       syscall.NewCallback(dataDAdvise),
		dUnadvise:     syscall.NewCallback(dataDUnadvise),
		enumDAdvise:   syscall.NewCallback(dataEnumDAdvise),
	}
	dropVtbl = iDropSourceVtbl{
		iUnknownVtbl: iUnknownVtbl{
			queryInterface: syscall.NewCallback(dropQI),
			addRef:         syscall.NewCallback(dropAddRef),
			release:        syscall.NewCallback(dropRelease),
		},
		queryContinue: syscall.NewCallback(dropQueryContinue),
		giveFeedback:  syscall.NewCallback(dropGiveFeedback),
	}
	enumVtbl = iEnumVtbl{
		iUnknownVtbl: iUnknownVtbl{
			queryInterface: syscall.NewCallback(enumQI),
			addRef:         syscall.NewCallback(enumAddRef),
			release:        syscall.NewCallback(enumRelease),
		},
		next:  syscall.NewCallback(enumNext),
		skip:  syscall.NewCallback(enumSkip),
		reset: syscall.NewCallback(enumReset),
		clone: syscall.NewCallback(enumClone),
	}
	asyncVtbl = iAsyncVtbl{
		iUnknownVtbl: iUnknownVtbl{
			queryInterface: syscall.NewCallback(asyncQI),
			addRef:         syscall.NewCallback(asyncAddRef),
			release:        syscall.NewCallback(asyncRelease),
		},
		setAsync: syscall.NewCallback(asyncSet),
		getAsync: syscall.NewCallback(asyncGet),
		startOp:  syscall.NewCallback(asyncStart),
		inOp:     syscall.NewCallback(asyncIn),
		endOp:    syscall.NewCallback(asyncEnd),
	}
	streamVtbl = iStreamVtbl{
		iUnknownVtbl: iUnknownVtbl{
			queryInterface: syscall.NewCallback(streamQI),
			addRef:         syscall.NewCallback(streamAddRef),
			release:        syscall.NewCallback(streamRelease),
		},
		read:         syscall.NewCallback(streamRead),
		write:        syscall.NewCallback(comENotimpl4),
		seek:         syscall.NewCallback(streamSeek),
		setSize:      syscall.NewCallback(comENotimpl2),
		copyTo:       syscall.NewCallback(comENotimpl5),
		commit:       syscall.NewCallback(streamCommit),
		revert:       syscall.NewCallback(comENotimpl1),
		lockRegion:   syscall.NewCallback(comENotimpl4),
		unlockRegion: syscall.NewCallback(comENotimpl4),
		stat:         syscall.NewCallback(streamStat),
		clone:        syscall.NewCallback(comENotimpl2),
	}
}

type dataObject struct {
	vtbl  *iDataObjectVtbl
	async asyncCap
	refs  int32

	ctx context.Context
	req Request

	asyncOn    int32
	inOp       int32
	copyDone   atomic.Bool
	hadContent atomic.Bool
	pending    atomic.Int32
}

type asyncCap struct {
	vtbl   *iAsyncVtbl
	parent *dataObject
}

type dropSource struct {
	vtbl *iDropSourceVtbl
	refs int32
}

type enumFmt struct {
	vtbl  *iEnumVtbl
	refs  int32
	fmts  []formatetc
	index int
}

type comStream struct {
	vtbl *iStreamVtbl
	refs int32

	owner    *dataObject
	item     Item
	jobID    string
	display  string
	total    int64
	done     int64
	pos      int64
	r        io.ReadCloser
	ctx      context.Context
	cancel   context.CancelFunc
	mu       sync.Mutex
	finished atomic.Bool
}

func newDataObject(ctx context.Context, req Request) *dataObject {
	d := &dataObject{vtbl: &dataVtbl, refs: 1, ctx: ctx, req: req, asyncOn: 1}
	d.async.vtbl = &asyncVtbl
	d.async.parent = d
	pin(uintptr(unsafe.Pointer(d)), d)
	return d
}

func newDropSource() *dropSource {
	d := &dropSource{vtbl: &dropVtbl, refs: 1}
	pin(uintptr(unsafe.Pointer(d)), d)
	return d
}

func (d *dataObject) addRef() uint32 {
	return uint32(atomic.AddInt32(&d.refs, 1))
}

func (d *dataObject) release() uint32 {
	n := atomic.AddInt32(&d.refs, -1)
	if n == 0 {
		unpin(uintptr(unsafe.Pointer(d)))
	}
	return uint32(n)
}

func (d *dropSource) release() uint32 {
	n := atomic.AddInt32(&d.refs, -1)
	if n == 0 {
		unpin(uintptr(unsafe.Pointer(d)))
	}
	return uint32(n)
}

func (d *dataObject) streamOpened() {
	d.hadContent.Store(true)
	d.pending.Add(1)
}

func (d *dataObject) streamClosed() {
	d.pending.Add(-1)
}

func dataQI(this uintptr, riid *windows.GUID, ppv *uintptr) uintptr {
	return protect("dataQI", func() uintptr {
		if ppv == nil {
			return eInvalidarg
		}
		d := (*dataObject)(unsafe.Pointer(this))
		switch {
		case guidEq(riid, &iidIUnknown), guidEq(riid, &iidIDataObject):
			*ppv = this
		case guidEq(riid, &iidIAsyncCap):
			*ppv = uintptr(unsafe.Pointer(&d.async))
		default:
			*ppv = 0
			return eNointerface
		}
		d.addRef()
		return sOK
	})
}

func dataAddRef(this uintptr) uintptr {
	return uintptr((*dataObject)(unsafe.Pointer(this)).addRef())
}

func dataRelease(this uintptr) uintptr {
	return uintptr((*dataObject)(unsafe.Pointer(this)).release())
}

func dataGetData(this uintptr, fe *formatetc, med *stgmedium) uintptr {
	return protect("dataGetData", func() uintptr {
		d := (*dataObject)(unsafe.Pointer(this))
		if fe == nil || med == nil {
			return eInvalidarg
		}
		*med = stgmedium{}
		switch fe.cfFormat {
		case cfFileGroupDesc:
			if fe.tymed&tymedHGlobal == 0 {
				return dvETymed
			}
			h, hr := allocHGlobal(PackDescriptors(d.req.Items))
			if hr != sOK {
				return hr
			}
			med.tymed = tymedHGlobal
			med.data = h
			return sOK
		case cfFileContents:
			if fe.tymed&tymedIStream == 0 {
				return dvETymed
			}
			it, ok := itemAt(d.req.Items, fe.lindex)
			if !ok {
				return dvELindex
			}
			st := newStream(d, it)
			med.tymed = tymedIStream
			med.data = uintptr(unsafe.Pointer(st))
			return sOK
		}
		return dvEFormatetc
	})
}

func dataGetDataHere(uintptr, *formatetc, *stgmedium) uintptr { return eNotimpl }

func dataQueryGetData(this uintptr, fe *formatetc) uintptr {
	return protect("dataQueryGetData", func() uintptr {
		if fe == nil {
			return eInvalidarg
		}
		d := (*dataObject)(unsafe.Pointer(this))
		switch fe.cfFormat {
		case cfFileGroupDesc:
			if fe.tymed&tymedHGlobal != 0 {
				return sOK
			}
			return dvETymed
		case cfFileContents:
			if fe.tymed&tymedIStream == 0 {
				return dvETymed
			}
			if fe.lindex == -1 {
				return sOK
			}
			if _, ok := itemAt(d.req.Items, fe.lindex); ok {
				return sOK
			}
			return dvELindex
		}
		return dvEFormatetc
	})
}

func dataCanonical(_ uintptr, in *formatetc, out *formatetc) uintptr {
	if in == nil || out == nil {
		return eInvalidarg
	}
	*out = *in
	out.ptd = 0
	return dataSSameFmt
}

func dataSetData(uintptr, *formatetc, *stgmedium, int32) uintptr { return eNotimpl }

func dataEnum(this uintptr, dir uint32, ppenum *uintptr) uintptr {
	return protect("dataEnum", func() uintptr {
		if ppenum == nil {
			return eInvalidarg
		}
		if dir != datadirGet {
			return eNotimpl
		}
		d := (*dataObject)(unsafe.Pointer(this))
		e := &enumFmt{
			vtbl: &enumVtbl,
			refs: 1,
			fmts: []formatetc{
				{cfFormat: cfFileGroupDesc, aspect: dvaspectContent, lindex: -1, tymed: tymedHGlobal},
				{cfFormat: cfFileContents, aspect: dvaspectContent, lindex: -1, tymed: tymedIStream},
			},
		}
		_ = d
		p := uintptr(unsafe.Pointer(e))
		pin(p, e)
		*ppenum = p
		return sOK
	})
}

func dataDAdvise(uintptr, *formatetc, uint32, uintptr, *uint32) uintptr { return oleEAdvise }
func dataDUnadvise(uintptr, uint32) uintptr                             { return oleEAdvise }
func dataEnumDAdvise(_ uintptr, ppenum *uintptr) uintptr {
	if ppenum != nil {
		*ppenum = 0
	}
	return oleEAdvise
}

func dropQI(this uintptr, riid *windows.GUID, ppv *uintptr) uintptr {
	if ppv == nil {
		return eInvalidarg
	}
	if guidEq(riid, &iidIUnknown) || guidEq(riid, &iidIDropSource) {
		*ppv = this
		atomic.AddInt32(&(*dropSource)(unsafe.Pointer(this)).refs, 1)
		return sOK
	}
	*ppv = 0
	return eNointerface
}

func dropAddRef(this uintptr) uintptr {
	return uintptr(atomic.AddInt32(&(*dropSource)(unsafe.Pointer(this)).refs, 1))
}

func dropRelease(this uintptr) uintptr {
	n := atomic.AddInt32(&(*dropSource)(unsafe.Pointer(this)).refs, -1)
	if n == 0 {
		unpin(this)
	}
	return uintptr(n)
}

func dropQueryContinue(_ uintptr, escape int32, keys uint32) uintptr {
	return protect("dropQueryContinue", func() uintptr {
		if escape != 0 {
			return dragDropCancel
		}
		if keys&mkLButton == 0 {
			return dragDropDrop
		}
		return sOK
	})
}

func dropGiveFeedback(uintptr, uint32) uintptr { return dragDropCursor }

func enumQI(this uintptr, riid *windows.GUID, ppv *uintptr) uintptr {
	if ppv == nil {
		return eInvalidarg
	}
	if guidEq(riid, &iidIUnknown) || guidEq(riid, &iidIEnumFORMATETC) {
		*ppv = this
		atomic.AddInt32(&(*enumFmt)(unsafe.Pointer(this)).refs, 1)
		return sOK
	}
	*ppv = 0
	return eNointerface
}

func enumAddRef(this uintptr) uintptr {
	return uintptr(atomic.AddInt32(&(*enumFmt)(unsafe.Pointer(this)).refs, 1))
}

func enumRelease(this uintptr) uintptr {
	n := atomic.AddInt32(&(*enumFmt)(unsafe.Pointer(this)).refs, -1)
	if n == 0 {
		unpin(this)
	}
	return uintptr(n)
}

func enumNext(this uintptr, celt uint32, rgelt *formatetc, fetched *uint32) uintptr {
	return protect("enumNext", func() uintptr {
		e := (*enumFmt)(unsafe.Pointer(this))
		if rgelt == nil || celt == 0 {
			return eInvalidarg
		}
		n := uint32(0)
		out := unsafe.Slice(rgelt, celt)
		for n < celt && e.index < len(e.fmts) {
			out[n] = e.fmts[e.index]
			e.index++
			n++
		}
		if fetched != nil {
			*fetched = n
		}
		if n < celt {
			return sFalse
		}
		return sOK
	})
}

func enumSkip(this uintptr, celt uint32) uintptr {
	e := (*enumFmt)(unsafe.Pointer(this))
	e.index += int(celt)
	if e.index > len(e.fmts) {
		e.index = len(e.fmts)
		return sFalse
	}
	return sOK
}

func enumReset(this uintptr) uintptr {
	(*enumFmt)(unsafe.Pointer(this)).index = 0
	return sOK
}

func enumClone(this uintptr, ppenum *uintptr) uintptr {
	if ppenum == nil {
		return eInvalidarg
	}
	e := (*enumFmt)(unsafe.Pointer(this))
	c := &enumFmt{vtbl: &enumVtbl, refs: 1, fmts: append([]formatetc{}, e.fmts...), index: e.index}
	p := uintptr(unsafe.Pointer(c))
	pin(p, c)
	*ppenum = p
	return sOK
}

func asyncQI(this uintptr, riid *windows.GUID, ppv *uintptr) uintptr {
	a := (*asyncCap)(unsafe.Pointer(this))
	if a.parent == nil {
		return eFail
	}
	if guidEq(riid, &iidIAsyncCap) {
		if ppv == nil {
			return eInvalidarg
		}
		*ppv = this
		a.parent.addRef()
		return sOK
	}
	return dataQI(uintptr(unsafe.Pointer(a.parent)), riid, ppv)
}

func asyncAddRef(this uintptr) uintptr {
	a := (*asyncCap)(unsafe.Pointer(this))
	return uintptr(a.parent.addRef())
}

func asyncRelease(this uintptr) uintptr {
	a := (*asyncCap)(unsafe.Pointer(this))
	return uintptr(a.parent.release())
}

func asyncSet(this uintptr, on int32) uintptr {
	atomic.StoreInt32(&(*asyncCap)(unsafe.Pointer(this)).parent.asyncOn, on)
	return sOK
}

func asyncGet(this uintptr, on *int32) uintptr {
	if on == nil {
		return eInvalidarg
	}
	*on = atomic.LoadInt32(&(*asyncCap)(unsafe.Pointer(this)).parent.asyncOn)
	return sOK
}

func asyncStart(this uintptr, _ uintptr) uintptr {
	atomic.StoreInt32(&(*asyncCap)(unsafe.Pointer(this)).parent.inOp, 1)
	return sOK
}

func asyncIn(this uintptr, on *int32) uintptr {
	if on == nil {
		return eInvalidarg
	}
	*on = atomic.LoadInt32(&(*asyncCap)(unsafe.Pointer(this)).parent.inOp)
	return sOK
}

func asyncEnd(this uintptr, _ uintptr, _ uintptr, _ uint32) uintptr {
	d := (*asyncCap)(unsafe.Pointer(this)).parent
	atomic.StoreInt32(&d.inOp, 0)
	d.copyDone.Store(true)
	return sOK
}

func newStream(d *dataObject, it Item) *comStream {
	ctx, cancel := context.WithCancel(d.ctx)
	s := &comStream{
		vtbl:    &streamVtbl,
		refs:    1,
		owner:   d,
		item:    it,
		jobID:   "drag-" + it.FileID + "-" + time.Now().Format("150405.000"),
		display: filepath.Base(it.RelPath),
		total:   it.Size,
		ctx:     ctx,
		cancel:  cancel,
	}
	if s.display == "" || s.display == "." {
		s.display = it.RelPath
	}
	pin(uintptr(unsafe.Pointer(s)), s)
	d.streamOpened()
	if d.req.AttachCancel != nil {
		d.req.AttachCancel(s.jobID, cancel)
	}
	if d.req.OnProgress != nil {
		d.req.OnProgress(s.jobID, s.display, 0, s.total, "running", "正在拖出到资源管理器")
	}
	return s
}

func (s *comStream) finish(state, msg string) {
	if !s.finished.CompareAndSwap(false, true) {
		return
	}
	if s.reqProgress() {
		s.owner.req.OnProgress(s.jobID, s.display, s.done, s.total, state, msg)
	}
	if s.owner.req.DetachCancel != nil {
		s.owner.req.DetachCancel(s.jobID)
	}
	s.owner.streamClosed()
}

func (s *comStream) reqProgress() bool {
	return s.owner != nil && s.owner.req.OnProgress != nil
}

func (s *comStream) openAt(pos int64) error {
	if s.r != nil && s.pos == pos {
		return nil
	}
	if s.r != nil && pos > s.pos {
		_, err := io.CopyN(io.Discard, s.r, pos-s.pos)
		if err != nil {
			return err
		}
		s.pos = pos
		return nil
	}
	if s.r != nil {
		_ = s.r.Close()
		s.r = nil
	}
	r, n, err := s.owner.req.Open(s.ctx, s.item.FileID)
	if err != nil {
		return err
	}
	if n > 0 && s.total <= 0 {
		s.total = n
	}
	if pos > 0 {
		if _, err := io.CopyN(io.Discard, r, pos); err != nil {
			r.Close()
			return err
		}
	}
	s.r = r
	s.pos = pos
	return nil
}

func streamQI(this uintptr, riid *windows.GUID, ppv *uintptr) uintptr {
	if ppv == nil {
		return eInvalidarg
	}
	if guidEq(riid, &iidIUnknown) || guidEq(riid, &iidIStream) || guidEq(riid, &iidISequentialStream) {
		*ppv = this
		atomic.AddInt32(&(*comStream)(unsafe.Pointer(this)).refs, 1)
		return sOK
	}
	*ppv = 0
	return eNointerface
}

func streamAddRef(this uintptr) uintptr {
	return uintptr(atomic.AddInt32(&(*comStream)(unsafe.Pointer(this)).refs, 1))
}

func streamRelease(this uintptr) uintptr {
	s := (*comStream)(unsafe.Pointer(this))
	n := atomic.AddInt32(&s.refs, -1)
	if n == 0 {
		unpin(this)
		s.mu.Lock()
		if s.r != nil {
			_ = s.r.Close()
			s.r = nil
		}
		s.mu.Unlock()
		if s.cancel != nil {
			s.cancel()
		}
		if !s.finished.Load() {
			state, msg := "failed", "拖出中断"
			if s.ctx.Err() != nil {
				state, msg = "canceled", "已取消"
			} else if s.total > 0 && s.done >= s.total {
				state, msg = "done", ""
			}
			s.finish(state, msg)
		}
	}
	return uintptr(n)
}

func streamRead(this uintptr, pv uintptr, cb uint32, pcbRead *uint32) uintptr {
	return protect("streamRead", func() uintptr {
		s := (*comStream)(unsafe.Pointer(this))
		if pv == 0 {
			return eInvalidarg
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := s.openAt(s.pos); err != nil {
			if s.ctx.Err() != nil {
				s.finish("canceled", "已取消")
				return eAbort
			}
			s.finish("failed", err.Error())
			return eFail
		}
		buf := unsafe.Slice((*byte)(unsafe.Pointer(pv)), cb)
		n, err := s.r.Read(buf)
		s.pos += int64(n)
		s.done += int64(n)
		if pcbRead != nil {
			*pcbRead = uint32(n)
		}
		if n > 0 && s.reqProgress() {
			s.owner.req.OnProgress(s.jobID, s.display, s.done, s.total, "running", "")
		}
		if err == io.EOF || (s.total > 0 && s.done >= s.total) {
			s.finish("done", "")
			if n == 0 {
				return sFalse
			}
			return sOK
		}
		if err != nil {
			if s.ctx.Err() != nil {
				s.finish("canceled", "已取消")
				return eAbort
			}
			s.finish("failed", err.Error())
			return eFail
		}
		return sOK
	})
}

func streamSeek(this uintptr, move int64, origin uint32, newPos *uint64) uintptr {
	return protect("streamSeek", func() uintptr {
		s := (*comStream)(unsafe.Pointer(this))
		s.mu.Lock()
		defer s.mu.Unlock()
		var dest int64
		switch origin {
		case streamSeekSet:
			dest = move
		case streamSeekCur:
			dest = s.pos + move
		case streamSeekEnd:
			dest = s.total + move
		default:
			return eInvalidarg
		}
		if dest < 0 {
			return eInvalidarg
		}
		if err := s.openAt(dest); err != nil {
			return eFail
		}
		if newPos != nil {
			*newPos = uint64(s.pos)
		}
		return sOK
	})
}

func streamStat(this uintptr, st *statstg, flag uint32) uintptr {
	return protect("streamStat", func() uintptr {
		if st == nil {
			return eInvalidarg
		}
		s := (*comStream)(unsafe.Pointer(this))
		*st = statstg{typ: stgtyStream, cbSize: uint64(s.total)}
		_ = flag
		return sOK
	})
}

func streamCommit(uintptr, uint32) uintptr { return sOK }

func comENotimpl1(uintptr) uintptr                            { return eNotimpl }
func comENotimpl2(uintptr, uintptr) uintptr                   { return eNotimpl }
func comENotimpl3(uintptr, uintptr, uintptr) uintptr          { return eNotimpl }
func comENotimpl4(uintptr, uintptr, uintptr, uintptr) uintptr { return eNotimpl }
func comENotimpl5(uintptr, uintptr, uintptr, uintptr, uintptr) uintptr {
	return eNotimpl
}
