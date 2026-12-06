package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var version = "dev"
var stableVersion = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)
var digestPattern = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
var client = &http.Client{Timeout: 30 * time.Minute}

type asset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
}

func latest(ctx context.Context, repo, name string, pattern *regexp.Regexp) (string, asset, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	response, err := get(ctx, "https://api.github.com/repos/"+repo+"/releases/latest")
	if err != nil {
		return "", asset{}, err
	}
	defer response.Body.Close()
	var release struct {
		Tag        string `json:"tag_name"`
		Draft      bool
		Prerelease bool
		Assets     []asset
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&release); err != nil {
		return "", asset{}, err
	}
	if release.Draft || release.Prerelease || !stableVersion.MatchString(release.Tag) {
		return "", asset{}, fmt.Errorf("正式发布版本无效")
	}
	for _, item := range release.Assets {
		if (item.Name == name || pattern != nil && pattern.MatchString(item.Name)) && item.URL == "https://github.com/"+repo+"/releases/download/"+release.Tag+"/"+item.Name && digestPattern.MatchString(item.Digest) {
			return strings.TrimPrefix(release.Tag, "v"), item, nil
		}
	}
	return "", asset{}, fmt.Errorf("发布缺少可验证的 %s", name)
}

func get(ctx context.Context, url string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("%s 返回 %s", request.URL.Host, response.Status)
	}
	return response, nil
}

func download(ctx context.Context, item asset, dest string, progress func(int64, int64)) error {
	return downloadPackage(ctx, item, dest, progress, false)
}

func downloadPackage(ctx context.Context, item asset, dest string, progress func(int64, int64), allowMissingDigest bool) error {
	response, err := get(ctx, item.URL)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	file, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer file.Close()
	hash := sha256.New()
	writer := io.MultiWriter(file, hash)
	buffer := make([]byte, 64<<10)
	var count int64
	var last time.Time
	for {
		n, readErr := response.Body.Read(buffer)
		if n > 0 {
			if _, err := writer.Write(buffer[:n]); err != nil {
				return err
			}
			count += int64(n)
			if time.Since(last) >= 100*time.Millisecond {
				progress(count, response.ContentLength)
				last = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	progress(count, response.ContentLength)
	if !(allowMissingDigest && item.Digest == "") && "sha256:"+hex.EncodeToString(hash.Sum(nil)) != item.Digest {
		return fmt.Errorf("SHA-256 校验失败")
	}
	return file.Close()
}

func stageBinary(downloadPath, archiveMember, target string) (string, error) {
	source, err := os.Open(downloadPath)
	if err != nil {
		return "", err
	}
	defer source.Close()
	var reader io.Reader = source
	if archiveMember != "" {
		compressed, err := gzip.NewReader(source)
		if err != nil {
			return "", err
		}
		defer compressed.Close()
		archive := tar.NewReader(compressed)
		for {
			entry, err := archive.Next()
			if err != nil {
				return "", fmt.Errorf("读取发布包中的 %s: %w", archiveMember, err)
			}
			if entry.Name == archiveMember && entry.Typeflag == tar.TypeReg {
				if entry.Size <= 0 || entry.Size > 128<<20 {
					return "", fmt.Errorf("发布包中的可执行文件大小无效")
				}
				reader = archive
				break
			}
		}
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	staged, err := os.CreateTemp(dir, ".envkit-binary-*")
	if err != nil {
		return "", err
	}
	path := staged.Name()
	keep := false
	defer func() {
		staged.Close()
		if !keep {
			os.Remove(path)
		}
	}()
	size, err := io.Copy(staged, io.LimitReader(reader, 128<<20+1))
	if err != nil {
		return "", err
	}
	if size == 0 || size > 128<<20 {
		return "", fmt.Errorf("可执行文件大小无效")
	}
	if err := staged.Chmod(0755); err != nil {
		return "", err
	}
	if err := staged.Close(); err != nil {
		return "", err
	}
	keep = true
	return path, nil
}
