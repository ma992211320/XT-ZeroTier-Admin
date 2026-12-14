package meshguard

// Native structures mirror fwpmtypes.h/fwptypes.h in the Windows SDK (x64).
// Rules use ALE connect authorization, covering TCP and UDP, including QUIC.
import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var dll = windows.NewLazySystemDLL("fwpuclnt.dll")
var (
	engineOpen   = dll.NewProc("FwpmEngineOpen0")
	engineClose  = dll.NewProc("FwpmEngineClose0")
	begin        = dll.NewProc("FwpmTransactionBegin0")
	commit       = dll.NewProc("FwpmTransactionCommit0")
	abort        = dll.NewProc("FwpmTransactionAbort0")
	subAdd       = dll.NewProc("FwpmSubLayerAdd0")
	filterAdd    = dll.NewProc("FwpmFilterAdd0")
	filterDelete = dll.NewProc("FwpmFilterDeleteByKey0")
	appID        = dll.NewProc("FwpmGetAppIdFromFileName0")
	free         = dll.NewProc("FwpmFreeMemory0")
	iphelper     = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("ConvertInterfaceIndexToLuid")
)

func guid(s string) windows.GUID {
	g, err := windows.GUIDFromString(s)
	if err != nil {
		panic(err)
	}
	return g
}

var (
	subkey         = guid("{700f9e68-ae37-4b98-a66a-6b103e78a93f}")
	layer4         = guid("{c38d57d1-05a7-4c33-904f-7fbceee60e82}")
	layer6         = guid("{4a72393b-319f-44bc-84c3-ba54dcb3b6b4}")
	fieldApp       = guid("{d78e1e87-8644-4ea5-9437-d809ecefc971}")
	fieldInterface = guid("{4cd62a49-59c3-4969-b7f3-bda5d32890a4}")
	fieldFlags     = guid("{632ce23b-5167-435c-86d7-e903684aa80c}")
	fieldPort      = guid("{c35a604d-d22b-4e1a-91b4-68f674ee674b}")
)

type display struct{ Name, Description *uint16 }
type blob struct {
	Size uint32
	_    uint32
	Data *byte
}
type value struct {
	Type uint32
	_    uint32
	Data uintptr
}
type condition struct {
	Key   windows.GUID
	Match uint32
	_     uint32
	Value value
}
type action struct {
	Type uint32
	Key  windows.GUID
}
type sublayer struct {
	Key      windows.GUID
	Display  display
	Flags    uint32
	_        uint32
	Provider *windows.GUID
	Data     blob
	Weight   uint16
	_        [6]byte
}
type filter struct {
	Key             windows.GUID
	Display         display
	Flags           uint32
	_               uint32
	Provider        *windows.GUID
	Data            blob
	Layer, SubLayer windows.GUID
	Weight          value
	Count           uint32
	_               uint32
	Conditions      *condition
	Action          action
	_               uint32
	Context         [16]byte
	Reserved        *windows.GUID
	ID              uint64
	EffectiveWeight value
}

func check(op string, code uintptr) error {
	if code != 0 {
		return fmt.Errorf("%s: Windows WFP 0x%08x", op, code)
	}
	return nil
}
func key(slot int) windows.GUID {
	b := sha256.Sum256([]byte(fmt.Sprintf("XTMeshHelper/app-guard/v1/%d", slot)))
	return windows.GUID{Data1: binary.LittleEndian.Uint32(b[:4]), Data2: binary.LittleEndian.Uint16(b[4:6]), Data3: binary.LittleEndian.Uint16(b[6:8]), Data4: [8]byte(b[8:16])}
}

func InterfaceLUID(index int) (uint64, error) {
	var luid uint64
	code, _, _ := iphelper.Call(uintptr(index), uintptr(unsafe.Pointer(&luid)))
	return luid, check("读取虚拟网卡", code)
}

// Apply replaces this product's filter slots in one transaction. Any failed
// operation rolls back to the old set, including failures during disable.
func Apply(rules []Rule) error {
	if unsafe.Sizeof(filter{}) != 200 || unsafe.Sizeof(condition{}) != 40 || unsafe.Sizeof(sublayer{}) != 72 {
		return fmt.Errorf("不支持的 WFP 结构体布局")
	}
	var engine windows.Handle
	code, _, _ := engineOpen.Call(0, 10 /* RPC_C_AUTHN_WINNT */, 0, 0, uintptr(unsafe.Pointer(&engine)))
	if err := check("打开网络保护", code); err != nil {
		return err
	}
	defer engineClose.Call(uintptr(engine))
	code, _, _ = begin.Call(uintptr(engine), 0)
	if err := check("开始保护事务", code); err != nil {
		return err
	}
	defer abort.Call(uintptr(engine))
	name, _ := windows.UTF16PtrFromString("XT 应用出口保护 v1")
	sub := sublayer{Key: subkey, Display: display{Name: name}, Flags: 1, Weight: 0xffff}
	code, _, _ = subAdd.Call(uintptr(engine), uintptr(unsafe.Pointer(&sub)), 0)
	if code != 0 && code != 0x80320009 /* FWP_E_ALREADY_EXISTS */ {
		return check("建立保护层", code)
	}
	for i := 0; i < 68; i++ {
		k := key(i)
		code, _, _ = filterDelete.Call(uintptr(engine), uintptr(unsafe.Pointer(&k)))
		if code != 0 && code != 0x80320003 {
			return check("更新旧保护规则", code)
		}
	}
	if len(rules) > 68 {
		return fmt.Errorf("保护规则过多")
	}
	for slot, rule := range rules {
		if err := add(engine, slot, rule, name); err != nil {
			return err
		}
	}
	code, _, _ = commit.Call(uintptr(engine))
	runtime.KeepAlive(name)
	return check("提交保护规则", code)
}

func add(engine windows.Handle, slot int, rule Rule, name *uint16) error {
	conditions := []condition{{Key: fieldFlags, Match: 8 /* FLAGS_NONE_SET */, Value: value{Type: 3 /* UINT32 */, Data: 1 /* IS_LOOPBACK */}}}
	var application *blob
	applicationPath := rule.Path
	matchApp := uint32(0)
	if rule.ExceptPath != "" {
		if rule.Path != "" || (!rule.DNS && rule.Port != 853) {
			return fmt.Errorf("无效 DNS 核心例外规则")
		}
		applicationPath = rule.ExceptPath
		matchApp = 10
	}
	if applicationPath != "" {
		path, err := windows.UTF16PtrFromString(applicationPath)
		if err != nil {
			return err
		}
		code, _, _ := appID.Call(uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(&application)))
		runtime.KeepAlive(path)
		if err := check("读取程序标识", code); err != nil {
			return err
		}
		defer free.Call(uintptr(unsafe.Pointer(&application)))
		conditions = append(conditions, condition{Key: fieldApp, Match: matchApp, Value: value{Type: 12 /* BYTE_BLOB */, Data: uintptr(unsafe.Pointer(application))}})
	}
	if rule.DNS && rule.Port == 0 {
		rule.Port = 53
	}
	if rule.Port != 0 {
		conditions = append(conditions, condition{Key: fieldPort, Value: value{Type: 2 /* UINT16 */, Data: uintptr(rule.Port)}})
	}
	var pin runtime.Pinner
	defer pin.Unpin()
	if !rule.IPv6 && rule.TUN != 0 {
		pin.Pin(&rule.TUN) // FWP_UINT64 stores a pointer inside a native union.
		conditions = append(conditions, condition{Key: fieldInterface, Match: 10 /* NOT_EQUAL */, Value: value{Type: 4 /* UINT64 pointer */, Data: uintptr(unsafe.Pointer(&rule.TUN))}})
	}
	f := filter{Key: key(slot), Display: display{Name: name}, Flags: 1 /* PERSISTENT */, Layer: layer4, SubLayer: subkey, Count: uint32(len(conditions)), Conditions: &conditions[0], Action: action{Type: 0x1001 /* BLOCK */}}
	if rule.IPv6 {
		f.Layer = layer6
	}
	var id uint64
	code, _, _ := filterAdd.Call(uintptr(engine), uintptr(unsafe.Pointer(&f)), 0, uintptr(unsafe.Pointer(&id)))
	runtime.KeepAlive(conditions)
	runtime.KeepAlive(application)
	runtime.KeepAlive(rule)
	return check("安装阻断规则", code)
}
