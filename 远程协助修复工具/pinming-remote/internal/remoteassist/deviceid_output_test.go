package remoteassist

import "testing"

func TestParseDeviceIDOutput(t *testing.T) {
	for _, tc := range []struct{ output, want string }{
		{"component starting\r\n509713809\r\n", "509713809"},
		{"509713809\n509713809", "509713809"},
		{"509713809\n8273178", ""},
		{"component is waiting for registration", ""},
	} {
		got, err := ParseDeviceIDOutput(tc.output)
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("ParseDeviceIDOutput(%q) = %q, %v", tc.output, got, err)
		}
	}
}
