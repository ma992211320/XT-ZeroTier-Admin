package scansync

import "testing"

func TestSingleFileSyncRespectsScopeAndDeletionPreference(t *testing.T) {
	for _, tc := range []struct {
		name        string
		keepDeleted bool
		removed     int
	}{
		{name: "mirror deletion", removed: 1},
		{name: "keep local copy", keepDeleted: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			const selected = "档案/2026/合同.txt"
			f.cfg.Rules = map[string]bool{"档案": false}
			f.cfg.FileRules = map[string]bool{selected: true}
			f.cfg.KeepDeleted = tc.keepDeleted
			f.source.snapshot.Dirs = []string{"档案", "档案/2026", "档案/空目录"}
			f.remote(selected, "first", "1")
			f.remote("档案/2026/未选择.txt", "skip", "1")
			f.remote("其他.txt", "skip", "1")
			f.run(1, 0, 0)
			f.check(selected, "first")
			f.absent("档案/2026/未选择.txt")
			f.absent("档案/空目录")
			f.absent("其他.txt")

			f.write("档案/2026/本机添加.txt", "local only")
			f.source.snapshot.Files = nil
			f.remote(selected, "second", "2")
			f.run(1, 0, 0)
			f.check(selected, "second")
			f.check("档案/2026/本机添加.txt", "local only")
			if got := len(f.source.opened); got != 2 {
				t.Fatalf("opened %d downloads; want only the selected file and update", got)
			}

			f.source.snapshot.Files = nil
			f.run(0, tc.removed, 0)
			if tc.keepDeleted {
				f.check(selected, "second")
			} else {
				f.absent(selected)
			}
			f.check("档案/2026/本机添加.txt", "local only")
		})
	}
}

func TestStoppingInheritedFileSyncKeepsItsLocalCopy(t *testing.T) {
	f := newFixture(t)
	const stopped = "档案/Contract.txt"
	const sibling = "档案/附件.txt"
	f.remote(stopped, "original", "1")
	f.remote(sibling, "original", "1")
	f.run(2, 0, 0)

	f.cfg.FileRules = map[string]bool{"档案/contract.TXT": false}
	f.source.snapshot.Files = nil
	f.remote(stopped, "new on storage", "2")
	f.run(0, 1, 0)
	f.check(stopped, "original")
	f.absent(sibling)

	f.source.snapshot.Files = nil
	f.run(0, 0, 0)
	f.check(stopped, "original")
}
