package meshtimezone

import "testing"

// Read only. Build validation never calls tzutil /s on the worker.
func TestWindowsCurrentTimezoneReadOnly(t *testing.T) {
	state, err := (WindowsSystem{}).Current()
	if err != nil || !state.Valid() {
		t.Fatal(state, err)
	}
}
