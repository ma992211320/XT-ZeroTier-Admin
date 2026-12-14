package meshcorecheck

import (
	"encoding/binary"
	"encoding/xml"
	"strings"
	"unicode/utf16"
)

// A portable candidate must never start an older installed scheduled task when
// its UI saves settings. Only run a task targeting the calling executable.
func TaskMatches(raw []byte, executable string) bool {
	if len(raw) >= 2 && ((raw[0] == 255 && raw[1] == 254) || (raw[0] == 254 && raw[1] == 255)) {
		little := raw[0] == 255
		words := make([]uint16, 0, (len(raw)-2)/2)
		for i := 2; i+1 < len(raw); i += 2 {
			if little {
				words = append(words, binary.LittleEndian.Uint16(raw[i:i+2]))
			} else {
				words = append(words, binary.BigEndian.Uint16(raw[i:i+2]))
			}
		}
		raw = []byte(string(utf16.Decode(words)))
	}
	// The bytes have been decoded above; XML's old encoding declaration is no
	// longer accurate and must not request a second UTF-16 decode.
	s := strings.TrimSpace(strings.TrimPrefix(string(raw), "\ufeff"))
	if strings.HasPrefix(s, "<?xml") {
		if end := strings.Index(s, "?>"); end >= 0 {
			s = s[end+2:]
		}
	}
	var task struct {
		Actions struct {
			Execs []struct {
				Command   string `xml:"Command"`
				Arguments string `xml:"Arguments"`
			} `xml:"Exec"`
		} `xml:"Actions"`
	}
	if xml.Unmarshal([]byte(s), &task) != nil || len(task.Actions.Execs) != 1 {
		return false
	}
	action := task.Actions.Execs[0]
	normalize := func(s string) string { return strings.ReplaceAll(strings.Trim(strings.TrimSpace(s), "\""), "/", "\\") }
	return strings.EqualFold(normalize(action.Command), normalize(executable)) && strings.TrimSpace(action.Arguments) == "--watch"
}
