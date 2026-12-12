package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const manifestURL = "https://raw.githubusercontent.com/Nyakooo/envkit-setup/envkit-manifest/manifest.json"

type manifestKey struct{}
type manifestData struct {
	Schema   int `json:"schema"`
	Packages map[string]struct {
		CheckedAt int64           `json:"checked_at"`
		Release   json.RawMessage `json:"release"`
	} `json:"packages"`
	stale bool
}

func sharedCachePath(file string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".cache", "envkit", file)
}

// All six workers share one fetch, even when the manifest server is unavailable.
func withManifest(ctx context.Context, force bool, ubuntu string) context.Context {
	return context.WithValue(ctx, manifestKey{}, sync.OnceValue(func() manifestData {
		return loadManifest(ctx, force, ubuntu)
	}))
}

func manifestRelease(ctx context.Context, repo, name string, pattern *regexp.Regexp) (string, asset, string) {
	load, ok := ctx.Value(manifestKey{}).(func() manifestData)
	if !ok {
		return "", asset{}, ""
	}
	snapshot := load()
	entry := snapshot.Packages[repo]
	tag, item, err := releaseAsset(entry.Release, repo, name, pattern)
	if err != nil || entry.CheckedAt <= 0 {
		return "", asset{}, ""
	}
	item.CachedAt = time.Unix(entry.CheckedAt, 0)
	if age := time.Since(item.CachedAt); snapshot.stale || age < 0 || age >= 3*time.Hour {
		return "", asset{}, fmt.Sprintf("，旧缓存 %s：v%s", item.CachedAt.Format("01-02 15:04"), tag)
	}
	return tag, item, ""
}

func readManifest(r io.Reader) (manifestData, []byte) {
	var m manifestData
	data, err := io.ReadAll(io.LimitReader(r, 4<<20+1))
	if err != nil || len(data) > 4<<20 || json.Unmarshal(data, &m) != nil || m.Schema != 1 || len(m.Packages) == 0 {
		return manifestData{}, nil
	}
	return m, data
}

func loadManifest(ctx context.Context, force bool, ubuntu string) manifestData {
	path := sharedCachePath("manifest.json")
	var cached manifestData
	if f, err := os.Open(path); err == nil {
		info, statErr := f.Stat()
		cached, _ = readManifest(f)
		f.Close()
		if !force && statErr == nil && cached.Schema == 1 {
			if age := time.Since(info.ModTime()); age >= 0 && age < 30*time.Minute {
				return cached
			}
		}
		cached.stale = true
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	resp, err := get(ctx, manifestURL)
	if err != nil {
		return cached
	}
	defer resp.Body.Close()
	m, data := readManifest(resp.Body)
	if data == nil {
		return cached
	}
	// An incomplete upstream release must not displace a usable disk cache.
	for _, e := range catalog {
		if p, ok := m.Packages[e.repo]; ok {
			if _, _, err := releaseAsset(p.Release, e.repo, e.file, e.releasePattern(ubuntu)); err != nil || p.CheckedAt <= 0 {
				return m
			}
		}
	}
	saveCache(path, data)
	return m
}

var apiSlot = make(chan struct{}, 1)

func githubAPI(ctx context.Context, url string) (*http.Response, error) {
	path := sharedCachePath("github-retry-at")
	if data, err := os.ReadFile(path); err == nil {
		if until, _ := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64); until > time.Now().Unix() {
			return nil, limitError(until)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	until := retryAt(resp)
	if until > 0 {
		saveCache(path, []byte(strconv.FormatInt(until, 10)))
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	resp.Body.Close()
	if until > 0 {
		return nil, limitError(until)
	}
	return nil, fmt.Errorf("api.github.com 返回 %s", resp.Status)
}

func limitError(until int64) error {
	return fmt.Errorf("GitHub 限流，%s 后重试", time.Unix(until, 0).Format("01-02 15:04:05"))
}

func retryAt(resp *http.Response) int64 {
	now := time.Now().Unix()
	exhausted := resp.Header.Get("X-RateLimit-Remaining") == "0"
	var until int64
	if exhausted {
		until, _ = strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64)
	}
	if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode != http.StatusForbidden {
		if until > now {
			return until
		}
		return 0
	}
	retry := resp.Header.Get("Retry-After")
	if seconds, err := strconv.ParseInt(retry, 10, 32); err == nil {
		until = max(until, now+seconds)
	} else if date, err := http.ParseTime(retry); err == nil {
		until = max(until, date.Unix())
	}
	if until > now {
		return until
	}
	if !exhausted && resp.StatusCode == http.StatusForbidden {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if !strings.Contains(strings.ToLower(string(body)), "rate limit") {
			return 0
		}
	}
	return now + 60
}
