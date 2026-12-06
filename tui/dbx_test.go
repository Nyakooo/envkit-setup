package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDBXChecksActualDebVersion(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "pkg", "DEBIAN")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	version := "0.6.77-beta.20261201.1"
	control := fmt.Sprintf("Package: dbx\nVersion: %s\nArchitecture: %s\nMaintainer: Test <test@example.com>\nDescription: test\n", version, runtime.GOARCH)
	if err := os.WriteFile(filepath.Join(dir, "control"), []byte(control), 0644); err != nil {
		t.Fatal(err)
	}
	deb := filepath.Join(home, "dbx.deb")
	if out, err := exec.Command("dpkg-deb", "--build", filepath.Join(home, "pkg"), deb).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	bin := filepath.Join(home, "bin")
	if err := os.MkdirAll(bin, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "dpkg-query"), []byte("#!/bin/sh\nprintf 'installed\\t%s' \"$DBX_TEST_VERSION\"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/repos/") {
			name := "DBX_0.6.77_" + runtime.GOARCH + ".deb"
			fmt.Fprintf(w, `{"tag_name":"v0.6.77","assets":[{"name":%q,"browser_download_url":%q,"digest":%q}]}`, name, "https://github.com/t8y2/dbx/releases/download/v0.6.77/"+name, "sha256:"+strings.Repeat("a", 64))
			return
		}
		http.ServeFile(w, r, deb)
	}))
	defer server.Close()
	old := client
	client = server.Client()
	client.Transport = rewriteTransport{base: client.Transport, url: server.URL}
	defer func() { client = old }()
	var entryDBX entry
	for _, e := range catalog {
		if e.pkg == "dbx" {
			entryDBX = e
			break
		}
	}
	if entryDBX.pkg == "" {
		t.Fatal("DBX missing from catalog")
	}
	for _, tc := range []struct {
		current string
		update  bool
	}{{"0.6.76", true}, {version, false}} {
		t.Setenv("DBX_TEST_VERSION", tc.current)
		result := check(context.Background(), entryDBX, home, "26.04")
		if result.next != version || result.update != tc.update {
			t.Fatalf("current %s: %+v", tc.current, result)
		}
	}
}
