package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"pinming-remote/internal/boxrelaystream"
)

type config struct {
	Listen         string                            `json:"listen"`
	AuthURL        string                            `json:"auth_url"`
	Networks       map[string]boxrelaystream.Network `json:"networks"`
	BytesPerSecond int                               `json:"bytes_per_second"`
}

func readConfig(path string) (config, error) {
	var c config
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (64<<10)+1))
	if err != nil || len(data) > 64<<10 {
		return c, errors.New("relay configuration is too large or unreadable")
	}
	var extra any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		return c, err
	}
	if err := decoder.Decode(&extra); err != io.EOF {
		return c, errors.New("configuration must contain one JSON object")
	}
	if c.BytesPerSecond == 0 {
		c.BytesPerSecond = 1 << 20
	}
	if addr, err := netip.ParseAddrPort(c.Listen); err != nil || addr.Addr() != netip.MustParseAddr("127.0.0.1") || addr.Port() == 0 {
		return c, errors.New("gateway must bind an explicit IPv4 loopback port")
	}
	return c, nil
}

func dialTarget(ctx context.Context, network boxrelaystream.Network, target netip.AddrPort) (net.Conn, error) {
	localAddrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	for _, addr := range localAddrs {
		prefix, err := netip.ParsePrefix(addr.String())
		if err == nil && prefix.Addr() == target.Addr() {
			return nil, errors.New("relay target is one of the gateway's own addresses")
		}
	}
	iface, err := net.InterfaceByName(network.Interface)
	if err != nil {
		return nil, err
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return nil, err
	}
	found := false
	for _, addr := range addrs {
		prefix, err := netip.ParsePrefix(addr.String())
		if err == nil && prefix == network.SourcePrefix {
			found = true
			break
		}
	}
	if !found || iface.Flags&net.FlagUp == 0 {
		return nil, errors.New("configured ZeroTier egress source unavailable")
	}
	dialer := net.Dialer{
		LocalAddr: &net.TCPAddr{IP: network.SourcePrefix.Addr().AsSlice()},
		ControlContext: func(ctx context.Context, _, _ string, raw syscall.RawConn) error {
			var setup error
			if err := raw.Control(func(fd uintptr) {
				setup = unix.BindToDevice(int(fd), iface.Name)
			}); err != nil {
				return err
			}
			return setup
		},
	}
	return dialer.DialContext(ctx, "tcp4", target.String())
}

func run(path string, check bool) error {
	c, err := readConfig(path)
	if err != nil {
		return err
	}
	authorize, err := boxrelaystream.LoopbackAuthorizer(c.AuthURL)
	if err != nil {
		return err
	}
	handler, err := boxrelaystream.NewGateway(c.Networks, authorize, dialTarget, c.BytesPerSecond)
	if err != nil {
		return err
	}
	if check {
		fmt.Println("XTBox TCP gateway configuration valid")
		return nil
	}
	server := &http.Server{
		Addr: c.Listen, Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 10 * time.Second,
		MaxHeaderBytes: 8 << 10,
	}
	log.Print("XTBox TCP gateway listening on loopback")
	return server.ListenAndServe()
}

func main() {
	path := flag.String("config", "/etc/xtbox-tcp-gateway.json", "gateway configuration file")
	check := flag.Bool("check", false, "validate without listening")
	flag.Parse()
	if err := run(*path, *check); err != nil {
		log.Fatal(err)
	}
}
