package boxrelayclient

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestSocketOwnedByChecksTheConnectedLoopbackEndpoint(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	client, err := net.Dial("tcp4", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	server, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	pid := uint32(os.Getpid())
	if !socketOwnedBy(client, pid) || socketOwnedBy(client, ^pid) {
		t.Fatal("Windows TCP table did not verify the accepted loopback peer and process ID")
	}
}

func TestDiscoveryReadsRegularFilesAndRejectsAliasedFiles(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "ZeroTier", "One")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	port := filepath.Join(path, "zerotier-one.port")
	if err := os.WriteFile(port, []byte("43444"), 0600); err != nil {
		t.Fatal(err)
	}
	h, err := openStateDirectory(root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	content, err := readControlFile(h, "zerotier-one.port", 16, false)
	if err != nil || string(content) != "43444" {
		t.Fatalf("reading the local control file: %v", err)
	}
	if _, err := readControlFile(h, "zerotier-one.port", 4, false); err == nil {
		t.Fatal("oversized state file accepted")
	}
	if err := os.Link(port, filepath.Join(path, "authtoken.secret")); err != nil {
		t.Skipf("cannot create an NTFS hard link: %v", err)
	}
	if _, err := readControlFile(h, "authtoken.secret", 128, false); err == nil {
		t.Fatal("aliased state file accepted")
	}
}
