package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReleaseCacheValidationAndRefresh(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	const repo = "test/example"
	const name = "app-linux"
	url := "https://api.github.com/repos/" + repo + "/releases/latest"
	calls := 0
	complete := false
	fail := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if fail {
			http.Error(w, "limited", http.StatusTooManyRequests)
			return
		}
		if !complete {
			fmt.Fprint(w, `{"tag_name":"v1.2.3","assets":[]}`)
			return
		}
		fmt.Fprintf(w, `{"tag_name":"v1.2.3","assets":[{"name":"app-linux","browser_download_url":"https://github.com/test/example/releases/download/v1.2.3/app-linux","digest":"sha256:%s"}]}`, strings.Repeat("a", 64))
	}))
	defer server.Close()
	oldClient := client
	client = server.Client()
	client.Transport = rewriteTransport{base: client.Transport, url: server.URL}
	defer func() { client = oldClient }()
	ctx := context.Background()
	if _, _, err := latest(ctx, repo, name, nil); err == nil {
		t.Fatal("incomplete release accepted")
	}
	if _, err := os.Stat(releaseCachePath(url)); !os.IsNotExist(err) {
		t.Fatalf("incomplete release cached: %v", err)
	}
	complete = true
	if _, _, err := latest(ctx, repo, name, nil); err != nil {
		t.Fatal(err)
	}
	if _, item, err := latest(ctx, repo, name, nil); err != nil || item.CachedAt.IsZero() || calls != 2 {
		t.Fatalf("cache not reused: %v, %d", err, calls)
	}
	if _, _, err := latest(context.WithValue(ctx, forceReleaseRefresh{}, true), repo, name, nil); err != nil || calls != 3 {
		t.Fatalf("forced refresh: %v, %d", err, calls)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(releaseCachePath(url), old, old); err != nil {
		t.Fatal(err)
	}
	fail = true
	if _, _, err := latest(ctx, repo, name, nil); err == nil || !strings.Contains(err.Error(), "旧缓存") || !strings.Contains(err.Error(), "v1.2.3") {
		t.Fatalf("missing stale warning: %v", err)
	}
}

func TestInvalidCachedReleaseIsDiscarded(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	url := "https://api.github.com/repos/test/example/releases/latest"
	cache := releaseCachePath(url)
	if err := os.MkdirAll(filepath.Dir(cache), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cache, []byte(`{"tag_name":"v1.0.0","assets":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := latest(context.Background(), "test/example", "app", nil); err == nil {
		t.Fatal("invalid cache accepted")
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatalf("invalid cache retained: %v", err)
	}
}

type rewriteTransport struct {
	base http.RoundTripper
	url  string
}

func (t rewriteTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	copy := r.Clone(r.Context())
	copy.URL.Scheme = "http"
	copy.URL.Host = strings.TrimPrefix(t.url, "http://")
	return t.base.RoundTrip(copy)
}
