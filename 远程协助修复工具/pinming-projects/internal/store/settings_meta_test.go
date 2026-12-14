package store

import "testing"

// 后加在 meta 里的开关重开库后要还在（自动更新开关以前只存内存，重启就丢）
func TestMetaBackedSettingsPersist(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Settings().LANDirectOn() || s.Settings().NoAutoUpdate {
		t.Fatal("缺省应为：局域网直连开、自动更新开")
	}
	if err := s.UpdateSettings(func(st *Settings) {
		st.NoAutoUpdate = true
		st.LANDirectOff = true
	}); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s2, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	st := s2.Settings()
	if !st.NoAutoUpdate || st.LANDirectOn() {
		t.Fatalf("重开后丢了设置: %+v", st)
	}
}
