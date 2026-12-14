// Windows x64 ABI for the pinned WinDivert distribution.
package boxrelaydriver

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"golang.org/x/sys/windows"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

type address struct {
	timestamp                        int64
	flags, reserved, index, subindex uint32
	padding                          [56]byte
}
type api struct{ open, recv, send, checksum, shutdown, close, set, compileFilter uintptr }

var library struct {
	sync.Mutex
	api api
}

func load() (api, error) {
	library.Lock()
	defer library.Unlock()
	if library.api.open != 0 {
		return library.api, nil
	}
	a, err := loadAPI()
	if err == nil {
		library.api = a
	}
	return a, err
}

func loadAPI() (api, error) {
	base, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFilesX64, 0)
	if err != nil {
		return api{}, err
	}
	dir := filepath.Join(base, "XTBoxRelay")
	for file, want := range map[string]string{"WinDivert.dll": "c1e060ee19444a259b2162f8af0f3fe8c4428a1c6f694dce20de194ac8d7d9a2", "WinDivert64.sys": "8da085332782708d8767bcace5327a6ec7283c17cfb85e40b03cd2323a90ddc2"} {
		f, err := os.Open(filepath.Join(dir, file))
		if err != nil {
			return api{}, err
		}
		h := sha256.New()
		_, err = io.Copy(h, io.LimitReader(f, 1<<20))
		f.Close()
		if err != nil {
			return api{}, err
		}
		if hex.EncodeToString(h.Sum(nil)) != want {
			return api{}, errors.New("driver integrity check failed")
		}
	}
	dll, err := windows.LoadLibraryEx(filepath.Join(dir, "WinDivert.dll"), 0, windows.LOAD_LIBRARY_SEARCH_SYSTEM32|windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR)
	if err != nil {
		return api{}, err
	}
	var a api
	for name, target := range map[string]*uintptr{"WinDivertOpen": &a.open, "WinDivertRecv": &a.recv, "WinDivertSend": &a.send, "WinDivertHelperCalcChecksums": &a.checksum, "WinDivertShutdown": &a.shutdown, "WinDivertClose": &a.close, "WinDivertSetParam": &a.set} {
		*target, err = windows.GetProcAddress(dll, name)
		if err != nil {
			windows.FreeLibrary(dll)
			return api{}, err
		}
	}
	// Optional diagnostic only. Missing this export cannot prevent capture.
	a.compileFilter, _ = windows.GetProcAddress(dll, "WinDivertHelperCompileFilter")
	return a, nil // retained for the lifetime of the service
}

type Handle struct {
	api
	handle uintptr
	index  uint32
}

func Open(filter string, index int) (*Handle, error) { return openPriority(filter, index, 0, 0) }

func openPriority(filter string, index int, priority int16, flags uintptr) (*Handle, error) {
	if index <= 0 || filter == "" {
		return nil, &SetupFailure{"capture_filter", errors.New("invalid scope")}
	}
	a, err := load()
	if err != nil {
		return nil, &SetupFailure{"driver_load", err}
	}
	c, err := windows.BytePtrFromString(filter)
	if err != nil {
		return nil, &SetupFailure{"capture_filter", err}
	}
	h, _, errNo := syscall.SyscallN(a.open, uintptr(unsafe.Pointer(c)), 0, uintptr(uint16(priority)), flags)
	runtime.KeepAlive(c)
	if h == ^uintptr(0) {
		if priority == 0 && flags == 0 && errNo == windows.ERROR_INVALID_PARAMETER && a.compileFilter != 0 {
			// Check the NETWORK-layer grammar only after Open fails. Neither
			// the filter nor WinDivert's textual diagnostics leave this call.
			valid, _, _ := syscall.SyscallN(a.compileFilter, uintptr(unsafe.Pointer(c)), 0, 0, 0, 0, 0)
			runtime.KeepAlive(c)
			if valid == 0 {
				return nil, &SetupFailure{"capture_filter", errNo}
			}
		}
		return nil, &SetupFailure{"driver_open", errNo}
	}
	d := &Handle{a, h, uint32(index)}
	for which, val := range []uintptr{64, 200, 131072} {
		ok, _, e := syscall.SyscallN(a.set, h, uintptr(which), val)
		if ok == 0 {
			d.Close()
			return nil, &SetupFailure{"driver_queue", e}
		}
	}
	return d, nil
}
func (d *Handle) StopCapture() { syscall.SyscallN(d.shutdown, d.handle, 1) }
func (d *Handle) Close()       { syscall.SyscallN(d.close, d.handle) }

func (d *Handle) write(p []byte, a *address) error {
	var n uint32
	ok, _, err := syscall.SyscallN(d.send, d.handle, uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(a)))
	runtime.KeepAlive(p)
	if ok == 0 {
		return err
	}
	if int(n) != len(p) {
		return io.ErrShortWrite
	}
	return nil
}
func (d *Handle) checksums(p []byte, a *address) bool {
	ok, _, _ := syscall.SyscallN(d.checksum, uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)), uintptr(unsafe.Pointer(a)), 0)
	runtime.KeepAlive(p)
	return ok != 0
}
func (d *Handle) Inbound(packet []byte) error {
	if len(packet) < 40 {
		return errors.New("invalid inbound TCP packet")
	}
	a := address{index: d.index}
	if !d.checksums(packet, &a) {
		return errors.New("invalid inbound checksum")
	}
	return d.write(packet, &a)
}

// OpenRedirect sees fallback target flows before the normal member handler.
// Unclaimed packets continue to the lower-priority member handle and native stack.
func OpenRedirect(filter string, index int) (*Handle, error) {
	return openPriority(filter, index, 10, 0)
}

// OpenObserver receives copies of handshakes. Delayed readers and full queues
// can lose observations, but cannot hold or drop the original packets.
func OpenObserver(filter string, index int) (*Handle, error) {
	const sniffRecvOnly = 1 | 4 // WINDIVERT_FLAG_SNIFF | WINDIVERT_FLAG_RECV_ONLY
	return openPriority(filter, index, 20, sniffRecvOnly)
}
func (d *Handle) ObserveDirections(observe func([]byte, bool, uint32)) error {
	p := make([]byte, 65535)
	for {
		var n uint32
		var a address
		ok, _, err := syscall.SyscallN(d.recv, d.handle, uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&a)))
		if ok == 0 {
			return err
		}
		if n > 0 && n <= uint32(len(p)) {
			observe(p[:n], a.flags&(1<<17) != 0, a.index)
		}
	}
}

func (d *Handle) Capture(consume func([]byte) bool) error {
	return d.captureDirections(true, func(p []byte, out bool, index uint32) bool {
		return out && index == d.index && consume(p)
	})
}

// A rejected packet is reinjected unchanged with its original direction,
// interface and checksum metadata.
func (d *Handle) CaptureDirections(consume func([]byte, bool, uint32) bool) error {
	return d.captureDirections(false, consume)
}
func (d *Handle) captureDirections(check bool, consume func([]byte, bool, uint32) bool) error {
	p := make([]byte, 65535)
	for {
		var n uint32
		var a address
		ok, _, err := syscall.SyscallN(d.recv, d.handle, uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&a)))
		if ok == 0 {
			return err
		}
		if n == 0 || n > uint32(len(p)) {
			continue
		}
		pkt := p[:n]
		if (!check || d.checksums(pkt, &a)) && consume(pkt, a.flags&(1<<17) != 0, a.index) {
			continue
		}
		if err := d.write(pkt, &a); err != nil {
			return err
		}
	}
}

// Capture filters are disjoint. No packet should ever be held by two handles.
type Group struct{ handles []*Handle }

func OpenGroup(filters []string, index int) (*Group, error) {
	if len(filters) == 0 || len(filters) > 9 {
		return nil, &SetupFailure{"capture_filter", errors.New("invalid capture filter count")}
	}
	g := &Group{}
	for _, filter := range filters {
		h, err := Open(filter, index)
		if err != nil {
			g.Close()
			return nil, err
		}
		g.handles = append(g.handles, h)
	}
	return g, nil
}
func (g *Group) Inbound(p []byte) error { return g.handles[0].Inbound(p) }
func (g *Group) StopCapture() {
	for _, h := range g.handles {
		h.StopCapture()
	}
}
func (g *Group) Close() {
	for _, h := range g.handles {
		h.Close()
	}
}
func (g *Group) Capture(consume func([]byte) bool) error {
	if len(g.handles) == 1 {
		return g.handles[0].Capture(consume)
	}
	ended := make(chan error, len(g.handles))
	for _, h := range g.handles {
		go func() { ended <- h.Capture(consume) }()
	}
	err := <-ended
	g.StopCapture()
	for i := 1; i < len(g.handles); i++ {
		<-ended
	}
	return err
}
