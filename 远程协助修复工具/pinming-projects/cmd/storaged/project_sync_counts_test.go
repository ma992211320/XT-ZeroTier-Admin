package main

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestProjectCountsAgreeWithFilters(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	counts, err := projectSyncCounts(ctx, root, "empty")
	if err != nil || counts.Complete || counts.Note == "" {
		t.Fatal(counts, err)
	}
	if _, err = os.Stat(mirrorIndexPath(root, "empty")); !os.IsNotExist(err) {
		t.Fatal("view created an index", err)
	}
	db := indexedDetailProject(t, root, "project", "synced", "new", "changed", "checking")
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	// Held files can have a pending row, no pending row, or an obsolete
	// remote entry. Only actual detail rows should enter the total.
	exec(`INSERT INTO remote VALUES('synced',1,0,'h'),('changed',2,2,'old'),('checking',3,0,'h'),
		('deleted',4,0,'h'),('held',5,0,'h'),('held-pending',6,0,'h');
		INSERT INTO remote_targets SELECT path,id,'cat' FROM remote;
		UPDATE local SET sha='h' WHERE path='synced'; DELETE FROM pending WHERE path='synced';
		INSERT INTO preserved VALUES('held'),('held-pending'),('no-remote');
		DELETE FROM pending WHERE path='held';`)
	check := func(full bool, synced, unsynced, checking int64) {
		t.Helper()
		counts, err := projectSyncCounts(ctx, root, "project")
		if err != nil || counts.Complete != full || counts.Synced != synced || counts.Unsynced != unsynced || counts.Checking != checking || (!full && counts.Note == "") {
			t.Fatal(counts, err)
		}
		for filter, want := range map[string]int64{"all": synced + unsynced + checking, "synced": synced, "unsynced": unsynced, "checking": checking} {
			page, err := projectSyncDetails(ctx, root, "project", SyncDetailQuery{Filter: filter, Limit: 100})
			if err != nil || int64(len(page.Rows)) != want {
				t.Fatal(filter, page, err)
			}
		}
	}
	check(true, 1, 3, 3)
	// Only committed changes should alter the number a user sees.
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec("DELETE FROM local WHERE path='synced'"); err != nil {
		t.Fatal(err)
	}
	check(true, 1, 3, 3)
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	check(true, 0, 4, 3)
	exec("UPDATE meta SET value='' WHERE key='remote'")
	check(false, 0, 0, 7)
	exec("DELETE FROM meta WHERE key='full'")
	check(false, 0, 0, 0)
}

func TestProjectCountsLargeIndex(t *testing.T) {
	if testing.Short() {
		t.Skip("creates a 210,000-file index")
	}
	root := t.TempDir()
	db := indexedDetailProject(t, root, "210k")
	_, err := db.Exec(`BEGIN;
		WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<210000)
		INSERT INTO local(path,size,mtime,stamp,sha,observed) SELECT printf('图纸/%06d合同.pdf',i),1234,10,'t','h',1 FROM seq;
		INSERT INTO remote SELECT path,rowid,size,sha FROM local;
		INSERT INTO remote_targets SELECT path,id,'图纸' FROM remote;
		DELETE FROM pending;
		INSERT INTO local(path,size,mtime,stamp,observed) VALUES('图纸/新增.pdf',1,10,'t',1);
		INSERT INTO pending VALUES('图纸/000002合同.pdf');
		COMMIT;`)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	counts, err := projectSyncCounts(context.Background(), root, "210k")
	if err != nil || !counts.Complete || counts.Synced != 209999 || counts.Unsynced != 1 || counts.Checking != 1 {
		t.Fatal(counts, err)
	}
	t.Logf("210001 indexed files counted in %v", time.Since(start))
}
