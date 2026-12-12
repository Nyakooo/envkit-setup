package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func mockGithub(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	server := httptest.NewServer(handler)
	old := client
	client = server.Client()
	client.Transport = rewriteTransport{base: client.Transport, url: server.URL}
	t.Cleanup(func() { client = old; server.Close() })
}

func manifestFixture(e entry, checked int64, digest string) string {
	return fmt.Sprintf(`{"schema":1,"packages":{%q:{"checked_at":%d,"release":{"tag_name":"v1.2.3","assets":[{"name":%q,"browser_download_url":"https://github.com/%s/releases/download/v1.2.3/%s","digest":%q}]}}}}`,
		e.repo, checked, e.file, e.repo, e.file, digest)
}

func manifestSoftware(t *testing.T) entry {
	t.Helper()
	for _, e := range catalog {
		if e.repo == "Nyakooo/ticktop" {
			return e
		}
	}
	t.Fatal("missing Ticktop")
	return entry{}
}

func TestManifestOncePerScanAndCache(t *testing.T) {
	e := manifestSoftware(t)
	var calls atomic.Int32
	mockGithub(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/manifest.json") {
			t.Errorf("unexpected fallback: %s", r.URL)
			w.WriteHeader(404)
			return
		}
		calls.Add(1)
		fmt.Fprint(w, manifestFixture(e, time.Now().Unix(), "sha256:"+strings.Repeat("a", 64)))
	})
	for i, force := range []bool{false, false, true} {
		m := newModel(context.Background(), t.TempDir(), "24.04")
		m.forceRefresh = force
		m.scan()
		var wg sync.WaitGroup
		for range 6 {
			wg.Go(func() {
				tag, a, err := latest(m.scanCtx, e.repo, e.file, nil)
				if err != nil || tag != "1.2.3" || a.CachedAt.IsZero() {
					t.Errorf("unexpected result %q, %+v, %v", tag, a, err)
				}
			})
		}
		wg.Wait()
		if calls.Load() != []int32{1, 1, 2}[i] {
			t.Fatalf("scan %d issued %d total requests", i, calls.Load())
		}
	}
}

func TestIncompleteManifestRecovers(t *testing.T) {
	e := manifestSoftware(t)
	var count atomic.Int32
	mockGithub(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/manifest.json") {
			http.Error(w, "permission denied", 403)
			return
		}
		digest := "sha256:" + strings.Repeat("b", 64)
		if count.Add(1) == 1 {
			digest = ""
		}
		fmt.Fprint(w, manifestFixture(e, time.Now().Unix(), digest))
	})
	scan := func() error {
		_, _, err := latest(withManifest(context.Background(), false, "24.04"), e.repo, e.file, nil)
		return err
	}
	if err := scan(); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("did not try API: %v", err)
	}
	for _, path := range []string{"manifest.json", "github-retry-at"} {
		if _, err := os.Stat(sharedCachePath(path)); !os.IsNotExist(err) {
			t.Errorf("unexpected cache file %s", path)
		}
	}
	if err := scan(); err != nil || count.Load() != 2 {
		t.Fatalf("missing recovery: %v", err)
	}
}

func TestManifestFailureAndSharedCooldown(t *testing.T) {
	e := manifestSoftware(t)
	var manifestCalls, apiCalls atomic.Int32
	until := time.Now().Add(30 * time.Minute).Unix()
	mockGithub(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/manifest.json") {
			manifestCalls.Add(1)
			w.WriteHeader(503)
			return
		}
		apiCalls.Add(1)
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(until, 10))
		w.WriteHeader(403)
	})
	path := sharedCachePath("manifest.json")
	saveCache(path, []byte(manifestFixture(e, time.Now().Add(-4*time.Hour).Unix(), "sha256:"+strings.Repeat("a", 64))))
	ctx := withManifest(context.Background(), true, "24.04")
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			tag, a, err := latest(ctx, e.repo, e.file, nil)
			if tag != "" || a.URL != "" || err == nil || !strings.Contains(err.Error(), "旧缓存") || !strings.Contains(err.Error(), "限流") {
				t.Errorf("stale data or missing notice: %q, %+v, %v", tag, a, err)
			}
		})
	}
	wg.Wait()
	if manifestCalls.Load() != 1 || apiCalls.Load() != 1 {
		t.Fatalf("manifest=%d api=%d", manifestCalls.Load(), apiCalls.Load())
	}
	if data, _ := os.ReadFile(sharedCachePath("github-retry-at")); string(data) != strconv.FormatInt(until, 10) {
		t.Fatalf("cooldown %q", data)
	}
	saveCache(sharedCachePath("github-retry-at"), []byte("1\n"))
	_, _, _ = latest(context.Background(), e.repo, e.file, nil)
	if apiCalls.Load() != 2 {
		t.Fatal("expired cooldown blocked retry")
	}
}

func TestSecondaryCooldown(t *testing.T) {
	for _, tc := range []struct {
		code  int
		delay string
		body  string
		min   int64
	}{
		{403, "", "secondary rate limit", 60}, {429, "", "", 60}, {403, "120", "", 120},
	} {
		w := httptest.NewRecorder()
		w.Header().Set("Retry-After", tc.delay)
		w.WriteHeader(tc.code)
		fmt.Fprint(w, tc.body)
		before := time.Now().Unix()
		if until := retryAt(w.Result()); until < before+tc.min {
			t.Errorf("%+v retry at %d", tc, until)
		}
	}
}

func TestDirectRefreshBeforeManifestRebuild(t *testing.T) {
	e := manifestSoftware(t)
	manifest := manifestFixture(e, time.Now().Unix(), "sha256:"+strings.Repeat("a", 64))
	d, _ := readManifest(strings.NewReader(manifest))
	mockGithub(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/manifest.json") {
			fmt.Fprint(w, manifest)
			return
		}
		fmt.Fprint(w, strings.ReplaceAll(string(d.Packages[e.repo].Release), "v1.2.3", "v1.2.4"))
	})
	direct := context.WithValue(context.Background(), forceReleaseRefresh{}, true)
	for _, ctx := range []context.Context{direct, withManifest(context.Background(), true, "24.04")} {
		if tag, _, err := latest(ctx, e.repo, e.file, nil); err != nil || tag != "1.2.4" {
			t.Fatalf("release regressed: %q, %v", tag, err)
		}
	}
}
