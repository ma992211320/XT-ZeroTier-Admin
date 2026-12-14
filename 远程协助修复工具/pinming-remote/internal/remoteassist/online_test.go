package remoteassist

import (
	"bytes"
	"context"
	"io"
	"net"
	"testing"
	"time"
)

func TestRegistrationReply(t *testing.T) {
	for _, tc := range []struct {
		name   string
		data   []byte
		online bool
		bad    bool
	}{
		{"online", []byte{24, 194, 1, 3, 10, 1, 128}, true, false},
		{"offline", []byte{24, 194, 1, 3, 10, 1, 0}, false, false},
		{"truncated", []byte{24, 194}, false, true},
		{"wrong message", []byte{24, 186, 1, 3, 10, 1, 128}, false, true},
		{"oversized", []byte{253, 255}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, e := readRegistrationReply(bytes.NewReader(tc.data))
			if (e != nil) != tc.bad || v != tc.online {
				t.Fatalf("online=%v err=%v", v, e)
			}
		})
	}
}

// Exercise a fragmented response over a stream and inspect the wire request.
func TestRegistrationExchange(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	done := make(chan error, 1)
	go func() {
		expected := []byte{44, 186, 1, 8, 18, 6, '1', '2', '3', '4', '5', '6'}
		got := make([]byte, len(expected))
		if _, err := io.ReadFull(server, got); err != nil {
			done <- err
			return
		}
		if !bytes.Equal(got, expected) {
			done <- io.ErrUnexpectedEOF
			return
		}
		for _, b := range []byte{24, 194, 1, 3, 10, 1, 128} {
			if _, err := server.Write([]byte{b}); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	online, err := queryRegistration(context.Background(), client, "123456")
	if err != nil || !online {
		t.Fatalf("online=%v error=%v", online, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
func TestRegistrationTimeoutIsUnknown(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if online, err := queryRegistration(ctx, client, "123456"); online || err == nil {
		t.Fatalf("timeout must be unknown: %v %v", online, err)
	}
}
