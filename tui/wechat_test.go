package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPrepareWeChatPackageWithoutDigest(t *testing.T) {
	dir := t.TempDir()
	control := filepath.Join(dir, "pkg", "DEBIAN")
	if err := os.MkdirAll(control, 0755); err != nil {
		t.Fatal(err)
	}
	data := "Package: wechat\nVersion: 2.0\nArchitecture: " + runtime.GOARCH + "\nMaintainer: Test <test@example.com>\nDescription: test\n"
	if err := os.WriteFile(filepath.Join(control, "control"), []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
	deb := filepath.Join(dir, "fixture.deb")
	if out, err := exec.Command("dpkg-deb", "--build", filepath.Join(dir, "pkg"), deb).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, deb) }))
	defer server.Close()
	task := taskPlan{item: entry{pkg: "wechat"}, state: result{next: "2.0", asset: asset{URL: server.URL}}}
	if _, err := preparePackage(context.Background(), task, dir, make(chan struct{}, 1), func(string, string) {}); err != nil {
		t.Fatal(err)
	}
}
