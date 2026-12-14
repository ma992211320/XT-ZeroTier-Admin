package store

import (
	"reflect"
	"testing"
)

func TestSortedByNameNatural(t *testing.T) {
	in := []string{"10客厅", "1.1玄关", "2卧室", "11阳台", "1客厅", "9厨房", "1.2过道", "1.10储物", "a资料", "B资料"}
	want := []string{"1客厅", "1.1玄关", "1.2过道", "1.10储物", "2卧室", "9厨房", "10客厅", "11阳台", "B资料", "a资料"}
	got := sortedByName(append([]string(nil), in...), func(s string) string { return s })
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}
