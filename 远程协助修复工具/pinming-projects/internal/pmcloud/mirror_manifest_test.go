package pmcloud

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func mirrorTestServer(t *testing.T, endpoint string, data any) *Storage {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if r.Method != "POST" || r.URL.Path != "/api/desktop/software/pmcloud/mirror/"+endpoint ||
			json.NewDecoder(r.Body).Decode(&body) != nil || body["install_id"] != "test-install" || body["refresh_token"] != "test-refresh" || body["project_id"] != "p" {
			t.Errorf("镜像请求范围或鉴权字段错误")
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": data})
	}))
	t.Cleanup(server.Close)
	return &Storage{API: API{Base: server.URL, HTTP: server.Client()}, InstallID: "test-install", Refresh: "test-refresh"}
}

func TestMirrorManifestRequiresCompleteScopedPage(t *testing.T) {
	for _, tc := range []string{"valid", "wrong project", "missing size", "missing dir", "parent dir", "absent category", "false end", "premature continuation", "missing cursor", "legacy response"} {
		t.Run(tc, func(t *testing.T) {
			row := map[string]any{"file_id": 9, "category": "图纸", "rel_dir": "", "name": "空文件", "size": 0, "sha256": strings.Repeat("a", 64)}
			data := map[string]any{"project_root_files": true, "protocol": 1, "project_id": "p", "after_id": 0, "upper_id": 9, "next_id": 9, "has_more": false, "files": []any{row}}
			switch tc {
			case "wrong project":
				data["project_id"] = "other"
			case "missing size":
				delete(row, "size")
			case "missing dir":
				delete(row, "rel_dir")
			case "parent dir":
				row["rel_dir"] = "a/../b"
			case "absent category":
				delete(row, "category")
			case "false end":
				data["upper_id"] = 10
			case "premature continuation":
				data["has_more"] = true
			case "missing cursor":
				delete(data, "next_id")
			case "legacy response":
				data = map[string]any{"files": []any{row}}
			}
			p, err := mirrorTestServer(t, "page", data).MirrorListPage(context.Background(), "p", 0, 0)
			if tc == "valid" {
				if err != nil || len(p.Files) != 1 || p.Files[0].Size != 0 || p.NextID != 9 || p.UpperID != 9 || p.HasMore {
					t.Fatalf("valid page: %v %v", p, err)
				}
			} else if err == nil {
				t.Fatal("accepted untrusted manifest")
			}
		})
	}
}

func TestMirrorHeadAndMutationConfirmations(t *testing.T) {
	ctx := context.Background()
	h := MirrorManifestDigest("p")
	AppendMirrorID(h, 1)
	AppendMirrorID(h, 20)
	want := fmt.Sprintf("%x", sha256.Sum256([]byte("pm-mirror-v1\np\n1\n20\n")))
	if got := fmt.Sprintf("%x", h.Sum(nil)); got != want {
		t.Fatal(got)
	}
	reply := map[string]any{"project_id": "p", "head": want, "project_root_files": true, "protocol": 1}
	head, err := mirrorTestServer(t, "head", reply).MirrorHead(ctx, "p")
	if err != nil || head != want {
		t.Fatalf("head: %s %v", head, err)
	}
	reply = map[string]any{"project_id": "other", "accepted": 2, "project_root_files": true, "protocol": 1}
	if err := mirrorTestServer(t, "drop-page", reply).MirrorDropPage(ctx, "p", []int64{2, 3}); err == nil {
		t.Fatal("accepted foreign drop")
	}
	src := MirrorFile{FileID: 3, Category: "A", Name: "a", Size: 0, SHA256: strings.Repeat("f", 64)}
	dest := Target{ProjectID: "p", ShareID: "s", Category: "B", Name: "b"}
	moved := src
	moved.FileID = 5
	moved.Name = dest.Name
	moved.Category = dest.Category
	reply = map[string]any{"project_root_files": true, "protocol": 1, "project_id": "p", "source_id": src.FileID, "file": moved}
	if f, err := mirrorTestServer(t, "move", reply).MirrorMove(ctx, "p", src, dest); f != moved || err != nil {
		t.Fatalf("move: %v %v", f, err)
	}
	moved.FileID = src.FileID
	reply["file"] = moved
	if _, err := mirrorTestServer(t, "move", reply).MirrorMove(ctx, "p", src, dest); err == nil {
		t.Fatal("accepted non-atomic unchanged file ID")
	}
}
