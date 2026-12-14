package main

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func TestMirrorJournalDecode(t *testing.T) {
	name := "报价[2026].xlsx"
	chars := utf16.Encode([]rune(name))
	buf := make([]byte, (60+len(chars)*2+7)&^7)
	le := binary.LittleEndian
	le.PutUint32(buf, uint32(len(buf)))
	le.PutUint16(buf[4:], 2)
	le.PutUint64(buf[8:], 177)
	le.PutUint64(buf[16:], 242)
	le.PutUint64(buf[24:], 55)
	le.PutUint32(buf[40:], 1)
	le.PutUint16(buf[56:], uint16(len(chars)*2))
	le.PutUint16(buf[58:], 60)
	for i, c := range chars {
		le.PutUint16(buf[60+i*2:], c)
	}
	calls := 0
	visit := func(parent, id uint64, s string, dir bool) error {
		calls++
		if parent != 242 || id != 177 || s != name || dir {
			t.Fatalf("record %d %d %q %v", parent, id, s, dir)
		}
		return nil
	}
	if ok, err := consumeMirrorUSNRecords(buf, 50, 56, visit); !ok || err != nil || calls != 1 {
		t.Fatal(ok, err, calls)
	}
	if ok, err := consumeMirrorUSNRecords(buf, 50, 55, visit); !ok || err != nil || calls != 1 {
		t.Fatal("upper bound", ok, err, calls)
	}
	le.PutUint32(buf[40:], 0x10000)
	if ok, _ := consumeMirrorUSNRecords(buf, 50, 56, visit); ok {
		t.Fatal("hard link change must reconcile")
	}
	le.PutUint32(buf[40:], 1)
	if ok, _ := consumeMirrorUSNRecords(buf[:len(buf)-1], 50, 56, visit); ok {
		t.Fatal("truncated record accepted")
	}
	le.PutUint16(buf[4:], 3)
	if ok, _ := consumeMirrorUSNRecords(buf, 50, 56, visit); ok {
		t.Fatal("unsupported layout accepted")
	}
}
