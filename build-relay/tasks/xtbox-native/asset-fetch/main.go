package main

import (
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var publicRepos = map[string]bool{
	"kitware/cmake": true, "ninja-build/ninja": true, "ip7z/7zip": true,
	"ffmpeg/ffmpeg": true, "ffmpeg/nv-codec-headers": true,
	"gpuopen-librariesandsdks/amf": true, "xiph/opus": true,
	"webmproject/libvpx": true, "libjpeg-turbo/libjpeg-turbo": true,
	"lu-zero/mfx_dispatch": true, "intel-mediasdk/mediasdk": true,
	"google/flatbuffers": true, "madler/zlib": true, "pkgconf/pkgconf": true,
	"microsoft/vcpkg-tool": true, "msys2/msys2-installer": true,
	"powershell/powershell": true, "mesonbuild/meson": true,
	"strawberryperl/perl-dist-strawberry": true, "mstorsjo/gas-preprocessor": true,
}

type progress struct {
	bytes int64
	last  time.Time
}

func (p *progress) Write(data []byte) (int, error) {
	p.bytes += int64(len(data))
	if time.Since(p.last) >= 5*time.Second {
		fmt.Fprintf(os.Stderr, "[XT asset cache] %.1f MB received\n", float64(p.bytes)/(1<<20))
		p.last = time.Now()
	}
	return len(data), nil
}

func download(client *http.Client, address, expected, destination string) error {
	response, err := client.Get(address)
	if err != nil {
		return fmt.Errorf("mirror connection failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.ContentLength > 512<<20 {
		return fmt.Errorf("mirror returned HTTP %d or an oversized file", response.StatusCode)
	}
	file, err := os.CreateTemp(filepath.Dir(destination), ".xt-asset-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	hash := sha512.New()
	n, copyErr := io.Copy(io.MultiWriter(file, hash, &progress{last: time.Now()}), io.LimitReader(response.Body, (512<<20)+1))
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil || n > 512<<20 {
		return fmt.Errorf("asset transfer incomplete or oversized")
	}
	if hex.EncodeToString(hash.Sum(nil)) != expected {
		return fmt.Errorf("asset SHA512 mismatch; file rejected")
	}
	return os.Rename(file.Name(), destination)
}

func assetSHA512(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha512.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: asset-fetch URL SHA512 DESTINATION")
		os.Exit(1)
	}
	origin, err := url.Parse(os.Args[1])
	if err != nil || origin.Scheme != "https" || origin.Host != "github.com" || origin.User != nil || origin.RawQuery != "" || origin.Fragment != "" {
		os.Exit(1)
	}
	parts := strings.Split(strings.Trim(origin.Path, "/"), "/")
	if len(parts) < 4 || !publicRepos[strings.ToLower(parts[0]+"/"+parts[1])] || (parts[2] != "archive" && !(len(parts) >= 6 && parts[2] == "releases" && parts[3] == "download")) {
		os.Exit(1)
	}
	expected := strings.ToLower(os.Args[2])
	if _, err := hex.DecodeString(expected); err != nil || len(expected) != 128 {
		os.Exit(1)
	}
	client := &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(request *http.Request, via []*http.Request) error {
		if len(via) > 8 || request.URL.Scheme != "https" {
			return fmt.Errorf("asset redirect rejected")
		}
		return nil
	}}
	fmt.Fprintln(os.Stderr, "[XT asset cache] Fetching SHA512-verified public asset:", origin.Host+origin.EscapedPath())
	for _, mirror := range []string{"https://gh-proxy.com/", "https://ghfast.top/"} {
		if err := downloadRanges(client, mirror+origin.String(), expected, os.Args[3]); err == nil {
			fmt.Fprintln(os.Stderr, "[XT asset cache] SHA512 verified")
			return
		} else {
			fmt.Fprintln(os.Stderr, "[XT asset cache]", err)
			if !errors.Is(err, errRangeUnsupported) {
				continue
			}
		}
		fullClient := *client
		fullClient.Timeout = 20 * time.Minute
		if err := download(&fullClient, mirror+origin.String(), expected, os.Args[3]); err == nil {
			fmt.Fprintln(os.Stderr, "[XT asset cache] SHA512 verified")
			return
		} else {
			fmt.Fprintln(os.Stderr, "[XT asset cache]", err)
		}
	}
	os.Exit(1)
}
