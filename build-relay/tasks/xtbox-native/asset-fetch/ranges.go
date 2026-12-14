package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

var errRangeUnsupported = errors.New("server does not support verified ranges")

// Parts survive interrupted tasks. The complete file is still accepted only
// after the original vcpkg SHA512 check; range metadata never replaces it.
func downloadRanges(client *http.Client, address, expected, destination string) error {
	req, _ := http.NewRequest("GET", address, nil)
	req.Header.Set("Range", "bytes=0-0")
	response, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("range connection failed")
	}
	response.Body.Close()
	value := response.Header.Get("Content-Range")
	if response.StatusCode != 206 || !strings.HasPrefix(value, "bytes 0-0/") {
		return errRangeUnsupported
	}
	size, err := strconv.ParseInt(strings.TrimPrefix(value, "bytes 0-0/"), 10, 64)
	if err != nil || size <= 0 || size > 512<<20 {
		return fmt.Errorf("invalid asset size")
	}
	directory := filepath.Join(filepath.Dir(destination), ".xt-assets", expected)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	const step int64 = 4 << 20
	count := int((size + step - 1) / step)
	tasks := make(chan int, count)
	for i := 0; i < count; i++ {
		tasks <- i
	}
	close(tasks)
	failures := make(chan error, count)
	var workers sync.WaitGroup
	for w := 0; w < 8; w++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := range tasks {
				start := int64(i) * step
				end := start + step - 1
				if end >= size {
					end = size - 1
				}
				part := filepath.Join(directory, strconv.Itoa(i))
				if info, err := os.Stat(part); err == nil && info.Mode().IsRegular() && info.Size() == end-start+1 {
					continue
				}
				var last error
				for attempt := 0; attempt < 3; attempt++ {
					last = downloadRange(client, address, part, start, end, size)
					if last == nil {
						break
					}
				}
				if last != nil {
					failures <- last
				}
			}
		}()
	}
	workers.Wait()
	close(failures)
	if err := <-failures; err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(destination), ".xt-asset-*")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	for i := 0; i < count; i++ {
		part, err := os.Open(filepath.Join(directory, strconv.Itoa(i)))
		if err != nil {
			temporary.Close()
			return err
		}
		_, err = io.Copy(temporary, part)
		part.Close()
		if err != nil {
			temporary.Close()
			return err
		}
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	actual, err := assetSHA512(temporary.Name())
	if err != nil || actual != expected {
		os.RemoveAll(directory)
		return fmt.Errorf("asset SHA512 mismatch; range cache rejected")
	}
	if err := os.Rename(temporary.Name(), destination); err != nil {
		return err
	}
	os.RemoveAll(directory)
	return nil
}

func downloadRange(client *http.Client, address, destination string, start, end, total int64) error {
	req, _ := http.NewRequest("GET", address, nil)
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	response, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("asset range connection failed")
	}
	defer response.Body.Close()
	if response.StatusCode != 206 || response.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", start, end, total) {
		return fmt.Errorf("asset range metadata mismatch")
	}
	file, err := os.CreateTemp(filepath.Dir(destination), ".part-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	n, copyErr := io.Copy(file, io.LimitReader(response.Body, end-start+2))
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil || n != end-start+1 {
		return fmt.Errorf("asset range truncated; verified previous parts retained")
	}
	if err := os.Rename(file.Name(), destination); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "[XT asset cache] Cached range %.1f/%.1f MB\n", float64(end+1)/(1<<20), float64(total)/(1<<20))
	return nil
}
