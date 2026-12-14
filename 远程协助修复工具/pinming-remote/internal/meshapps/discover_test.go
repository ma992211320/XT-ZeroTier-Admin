package meshapps

import (
	"os"
	"path/filepath"
	"testing"
)

func file(t *testing.T, root, rel string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not executed"), 0600); err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return canonical
}
func TestNativeAndExtensionDiscoveryReturnsActualExistingPaths(t *testing.T) {
	root := t.TempDir()
	native := file(t, root, ".local/bin/claude.exe")
	extension := file(t, root, ".vscode/extensions/openai.chatgpt-1.2.3/bin/windows-x86_64/codex.exe")
	got := Discover(Input{Home: root, Processes: []Process{{Path: native}}})
	if len(got) != 2 {
		t.Fatal(got)
	}
	found := map[string]Candidate{}
	for _, c := range got {
		found[c.Path] = c
	}
	if !found[native].Running || !found[native].AutoSelect || found[extension].ID != "codex" {
		t.Fatal(got)
	}
}
func TestUnknownNodeIsNotGuessedAndKnownCLIRequiresExplicitSelection(t *testing.T) {
	root := t.TempDir()
	node := file(t, root, "node.exe")
	entry := file(t, root, "node_modules/@anthropic-ai/claude-code/cli.js")
	got := Discover(Input{Processes: []Process{{Path: node, Args: []string{"--prompt", "claude-code"}}}})
	if len(got) != 0 {
		t.Fatal("unrelated Node runtime guessed", got)
	}
	got = Discover(Input{Processes: []Process{{Path: node, Args: []string{node, entry, "--token=never-return-this"}}}})
	if len(got) != 1 || !got[0].SharedRuntime || got[0].AutoSelect || got[0].Path != node {
		t.Fatal(got)
	}
}
func TestMissingProgramsAndDirectoriesAreNotCandidates(t *testing.T) {
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "claude.exe"), 0700)
	got := Discover(Input{PathDirs: []string{root}, Registered: []Candidate{{ID: "claude", Path: filepath.Join(root, "missing.exe")}}})
	if len(got) != 0 {
		t.Fatal(got)
	}
}

func TestSharedWebViewIsOfferedOnlyForObservedAppChild(t *testing.T) {
	root := t.TempDir()
	app := file(t, root, "ChatGPT.exe")
	view := file(t, root, "EdgeWebView/msedgewebview2.exe")
	got := Discover(Input{Processes: []Process{{PID: 1, Path: app}, {PID: 2, Parent: 1, Path: view}, {PID: 3, Parent: 99, Path: view}}})
	var views int
	for _, candidate := range got {
		if candidate.Path == view {
			views++
			if candidate.ID != "codex" || candidate.AutoSelect || !candidate.SharedRuntime {
				t.Fatal(candidate)
			}
		}
	}
	if views != 1 {
		t.Fatal(got)
	}
	got = Discover(Input{Processes: []Process{{PID: 3, Parent: 99, Path: view}}})
	if len(got) != 0 {
		t.Fatal("unrelated shared browser was guessed", got)
	}
}
