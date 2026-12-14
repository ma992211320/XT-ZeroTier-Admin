//go:build windows

package boxrelayclient

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const serviceName = "ZeroTierOneService"

func trustedSID(s *windows.SID) bool {
	if s == nil {
		return false
	}
	switch s.String() {
	case "S-1-5-18", "S-1-5-32-544", "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464":
		return true // SYSTEM, Administrators, TrustedInstaller
	}
	return false
}

// Open only direct children of an already-open directory. A junction or a
// replacement of an ancestor name cannot redirect the next relative open.
func openStateChild(parent windows.Handle, name string, directory, signing bool) (windows.Handle, error) {
	var access uint32
	if !directory {
		access = windows.FILE_READ_DATA
	}
	if signing {
		access |= windows.READ_CONTROL
	}
	h, err := openStateChildHandle(parent, name, directory, access)
	if err != nil {
		return 0, err
	}
	if err := validateStateObject(h, directory, signing); err != nil {
		windows.CloseHandle(h)
		return 0, err
	}
	return h, nil
}

func openStateChildHandle(parent windows.Handle, name string, directory bool, access uint32) (windows.Handle, error) {
	objectName, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return 0, err
	}
	attributes := windows.OBJECT_ATTRIBUTES{
		RootDirectory: parent,
		ObjectName:    objectName,
		Attributes:    windows.OBJ_CASE_INSENSITIVE | windows.OBJ_DONT_REPARSE,
	}
	attributes.Length = uint32(unsafe.Sizeof(attributes))
	access |= windows.FILE_READ_ATTRIBUTES | windows.SYNCHRONIZE
	options := uint32(windows.FILE_OPEN_REPARSE_POINT | windows.FILE_SYNCHRONOUS_IO_NONALERT)
	if directory {
		access |= windows.FILE_TRAVERSE
		options |= windows.FILE_DIRECTORY_FILE
		if access&windows.WRITE_OWNER != 0 {
			options |= windows.FILE_OPEN_FOR_BACKUP_INTENT
		}
	} else {
		options |= windows.FILE_NON_DIRECTORY_FILE
	}
	var h windows.Handle
	var status windows.IO_STATUS_BLOCK
	share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE)
	if access&windows.WRITE_DAC != 0 {
		share = windows.FILE_SHARE_READ
	}
	err = windows.NtCreateFile(&h, access, &attributes, &status, nil, 0,
		share, windows.FILE_OPEN, options, 0, 0)
	if err != nil {
		return 0, err
	}
	return h, nil
}

func validateStateObject(h windows.Handle, directory, signing bool) error {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		directory != (info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) ||
		!directory && info.NumberOfLinks != 1 {
		return errors.New("unexpected ZeroTier state object")
	}
	if !signing {
		// The port and token are inputs to an authenticated, PID-verified
		// loopback exchange. Inherited ACEs and the owner are not its trust anchor.
		return nil
	}
	return verifySigningPermissions(h, directory)
}

func verifySigningPermissions(h windows.Handle, directory bool) error {
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil || sd == nil {
		return ErrIdentityACL
	}
	return verifySigningDescriptor(sd, directory)
}

func verifySigningDescriptor(sd *windows.SECURITY_DESCRIPTOR, directory bool) error {
	owner, _, err := sd.Owner()
	if err != nil || !trustedSID(owner) {
		return ErrIdentityACL
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		return ErrIdentityACL
	}
	const fileDeleteChild = 0x0040
	mask := windows.ACCESS_MASK(windows.GENERIC_ALL | windows.GENERIC_WRITE | windows.DELETE | windows.WRITE_DAC | windows.WRITE_OWNER | fileDeleteChild)
	if !directory {
		mask |= windows.GENERIC_READ | windows.FILE_READ_DATA | windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA | windows.FILE_WRITE_EA | windows.FILE_WRITE_ATTRIBUTES
	}
	// Directory-only creation and attribute rights do not grant the right to
	// replace the direct pinned child; reparse traversal is also disallowed.
	for i := uint16(0); i < dacl.AceCount; i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, uint32(i), &ace); err != nil {
			return ErrIdentityACL
		}
		if ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 || ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE || ace.Mask&mask == 0 {
			continue
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || !trustedSID((*windows.SID)(unsafe.Pointer(&ace.SidStart))) {
			return ErrIdentityACL
		}
	}
	return nil
}

func openStateDirectory(base string, signing bool) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(base)
	if err != nil || !filepath.IsAbs(base) {
		return 0, ErrLocalConfig
	}
	root, err := windows.CreateFile(name, windows.FILE_TRAVERSE|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(root)
	zt, err := openStateChild(root, "ZeroTier", true, signing)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(zt)
	return openStateChild(zt, "One", true, signing)
}

// Pin the process identified by the service manager for the duration of the
// query. No program is started and no user-supplied path is executed.
func serviceProcess() (uint32, windows.Handle, error) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return 0, 0, err
	}
	defer windows.CloseServiceHandle(scm)
	name, _ := windows.UTF16PtrFromString(serviceName)
	handle, err := windows.OpenService(scm, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return 0, 0, err
	}
	defer windows.CloseServiceHandle(handle)
	s := &mgr.Service{Handle: handle}
	status, err := s.Query()
	if err != nil || status.State != svc.Running || status.ProcessId == 0 {
		return 0, 0, errors.New("ZeroTier service is not running")
	}
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, status.ProcessId)
	if err != nil {
		return 0, 0, err
	}
	return status.ProcessId, process, nil
}

var getExtendedTcpTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

// Check the connected socket's reverse tuple and owning PID before writing the
// token. A different local process holding the port cannot receive credentials.
func socketOwnedBy(conn net.Conn, pid uint32) bool {
	local, ok := conn.LocalAddr().(*net.TCPAddr)
	if !ok || !local.IP.Equal(net.IPv4(127, 0, 0, 1)) {
		return false
	}
	remote, ok := conn.RemoteAddr().(*net.TCPAddr)
	if !ok || !remote.IP.Equal(net.IPv4(127, 0, 0, 1)) {
		return false
	}
	const tcpTableOwnerPIDConnections = 4
	var size uint32
	for range 3 {
		var data []byte
		var pointer unsafe.Pointer
		if size != 0 {
			if size < 4 || size > 4<<20 {
				return false
			}
			data = make([]byte, size)
			pointer = unsafe.Pointer(&data[0])
		}
		code, _, _ := getExtendedTcpTable.Call(uintptr(pointer), uintptr(unsafe.Pointer(&size)), 0, windows.AF_INET, tcpTableOwnerPIDConnections, 0)
		if code == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			continue
		}
		if code != 0 || int(size) > len(data) || size < 4 {
			return false
		}
		return ownsLoopback(data[:size], local.Port, remote.Port, pid)
	}
	return false
}

func readControlFile(home windows.Handle, name string, limit int64, signing bool) ([]byte, error) {
	h, err := openStateChild(home, name, false, signing)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(h), name)
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		clear(data)
		return nil, errors.New("cannot read the bounded ZeroTier state file")
	}
	return data, nil
}

func Discover(ctx context.Context) (map[string]Local, error) {
	pid, process, err := serviceProcess()
	if err != nil {
		return nil, ErrLocalService
	}
	defer windows.CloseHandle(process)
	base, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return nil, ErrLocalConfig
	}
	home, err := openStateDirectory(base, false)
	if err != nil {
		return nil, ErrLocalConfig
	}
	defer windows.CloseHandle(home)
	portFile, portReadErr := readControlFile(home, "zerotier-one.port", 16, false)
	port, portParseErr := strconv.ParseUint(strings.TrimSpace(string(portFile)), 10, 16)
	defaultPort := portReadErr != nil || portParseErr != nil || port == 0
	if defaultPort {
		port = 9993 // still requires the connected socket to belong to the SCM PID
	}
	tokenFile, err := readControlFile(home, "authtoken.secret", 128, false)
	if err != nil {
		return nil, ErrLocalToken
	}
	defer clear(tokenFile)
	info, networks, err := queryLocalAPI(ctx, uint16(port), tokenFile, func(c net.Conn) bool { return socketOwnedBy(c, pid) })
	if err != nil {
		if defaultPort && !errors.Is(err, ErrLocalToken) {
			return nil, ErrLocalPort
		}
		return nil, err
	}
	adapters, err := systemAdapters()
	if err != nil {
		return nil, ErrLocalAdapters
	}
	return parseLocal(info, networks, adapters)
}

func signLocal(l Local, msg []byte) (string, error) {
	base, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return "", ErrIdentityDir
	}
	home, err := openStateDirectory(base, true)
	if err != nil {
		if errors.Is(err, ErrIdentityACL) {
			return "", ErrIdentityACL
		}
		return "", ErrIdentityDir
	}
	defer windows.CloseHandle(home)
	identity, err := readControlFile(home, "identity.secret", 1024, true)
	if err != nil {
		if errors.Is(err, ErrIdentityACL) {
			return "", ErrIdentityACL
		}
		return "", ErrIdentityFile
	}
	defer clear(identity)
	signature, err := signIdentity(identity, l.Node, msg)
	if err != nil {
		return "", ErrIdentityKey
	}
	return signature, nil
}
