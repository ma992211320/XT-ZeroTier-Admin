package windrag

import "testing"

func TestPinUnpinKeepsObject(t *testing.T) {
	type box struct{ n int }
	obj := &box{n: 7}
	p := uintptr(1)
	if liveHas(p) {
		t.Fatal("空表不应命中")
	}
	pin(p, obj)
	if !liveHas(p) || liveCount() < 1 {
		t.Fatal("登记后应能查到")
	}
	unpin(p)
	if liveHas(p) {
		t.Fatal("移除后不应还在表里")
	}
}
