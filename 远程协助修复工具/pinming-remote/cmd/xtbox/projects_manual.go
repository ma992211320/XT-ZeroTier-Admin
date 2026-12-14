package main

import (
	_ "embed"
	"net/http"
	"strings"
)

// Replace the example network ID here and in frontend/projects-manual.html for deployment.
const projectsManualNetworkID = "aabbccdd01987427"

//go:embed frontend/projects-manual.html
var projectsManualHTML string

func hasProjectsManualNetwork(networks []networkItem) bool {
	for _, network := range networks {
		if network.Status == "OK" && strings.EqualFold(network.ID, projectsManualNetworkID) {
			return true
		}
	}
	return false
}

func projectsManualHandler(allowed func() bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects-manual.html" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !allowed() {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("<!doctype html><html lang=zh-CN><meta charset=utf-8><title>使用手册</title><p>此电脑尚未获得指定网络的授权。请返回 XT盒子检查网络状态，再重新打开使用手册。</p></html>"))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(projectsManualHTML))
	})
}
