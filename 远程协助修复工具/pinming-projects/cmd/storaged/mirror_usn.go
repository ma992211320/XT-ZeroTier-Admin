package main

import (
	"encoding/binary"
	"errors"
	"unicode/utf16"
)

// Walk only V2 records. Unknown layouts require a directory reconciliation.
func consumeMirrorUSNRecords(data []byte, first, end uint64, visit func(uint64, uint64, string, bool) error) (bool, error) {
	le := binary.LittleEndian
	for len(data) > 0 {
		if len(data) < 60 || le.Uint16(data[4:]) != 2 {
			return false, nil
		}
		length := int(le.Uint32(data))
		if length < 60 || length > len(data) || length%8 != 0 {
			return false, nil
		}
		usn := le.Uint64(data[24:])
		if usn >= end {
			return true, nil
		}
		nameLen, off := int(le.Uint16(data[56:])), int(le.Uint16(data[58:]))
		if usn < first || nameLen == 0 || off < 60 || off%2 != 0 || nameLen%2 != 0 || nameLen > length-off {
			return false, nil
		}
		// A hard link can be written through another name or parent. Reconcile the
		// whole project when its set of links changes, including the surviving name.
		const hardLinkChange = 0x10000
		if le.Uint32(data[40:])&hardLinkChange != 0 {
			return false, nil
		}
		units := make([]uint16, nameLen/2)
		for i := range units {
			units[i] = le.Uint16(data[off+2*i:])
		}
		name := string(utf16.Decode(units))
		if name == "" {
			return false, errors.New("变更日志中的名称为空")
		}
		if err := visit(le.Uint64(data[16:]), le.Uint64(data[8:]), name, le.Uint32(data[52:])&0x10 != 0); err != nil {
			return false, err
		}
		data = data[length:]
	}
	return true, nil
}
