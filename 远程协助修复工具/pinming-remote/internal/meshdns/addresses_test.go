package meshdns

import (
	"reflect"
	"testing"
)

func TestStaticDNSPreservesConfiguredOrderAndSeparators(t *testing.T) {
	for _, text := range []string{"114.114.114.114,122.228.2.75", "114.114.114.114 122.228.2.75", "114.114.114.114;\t122.228.2.75"} {
		got, err := parseStaticDNS(text)
		if err != nil || !reflect.DeepEqual(got, []string{"114.114.114.114", "122.228.2.75"}) {
			t.Fatal(got, err)
		}
	}
}
func TestNativeDNSSeparatesIPFamiliesAndDeduplicates(t *testing.T) {
	v4, v6, err := splitDNSAddresses([]string{"192.168.1.1", "fe80::1%3", "::ffff:192.168.1.1", "2001:4860:4860::8888"})
	if err != nil || !reflect.DeepEqual(v4, []string{"192.168.1.1"}) || !reflect.DeepEqual(v6, []string{"fe80::1%3", "2001:4860:4860::8888"}) {
		t.Fatal(v4, v6, err)
	}
	if v4, v6, err = splitDNSAddresses(nil); err != nil || len(v4) != 0 || len(v6) != 0 {
		t.Fatal(v4, v6, err)
	}
}
func TestStaticDNSCannotSilentlyBecomeAutomatic(t *testing.T) {
	for _, text := range []string{"", "bad DNS", "2001:4860:4860::8888", "8.8.8.8,invalid"} {
		if _, err := parseStaticDNS(text); err == nil {
			t.Fatal("accepted invalid IPv4 static state", text)
		}
	}
}
