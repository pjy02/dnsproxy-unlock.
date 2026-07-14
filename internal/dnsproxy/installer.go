package dnsproxy

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/pjy02/dnsproxy-unlock/internal/paths"
)

const latestReleaseAPI = "https://api.github.com/repos/AdguardTeam/dnsproxy/releases/latest"

type Installer struct {
	Paths  paths.Paths
	Client *http.Client
}

type release struct {
	TagName string  `json:"tag_name"`
	Assets  []asset `json:"assets"`
}

type asset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest"`
}

func NewInstaller(p paths.Paths) *Installer {
	return &Installer{Paths: p, Client: &http.Client{Timeout: 90 * time.Second}}
}

func (i *Installer) InstallLatest(ctx context.Context, allowUnverified bool) (string, error) {
	arch, err := releaseArch()
	if err != nil {
		return "", err
	}
	var rel release
	if err := i.getJSON(ctx, latestReleaseAPI, &rel); err != nil {
		return "", err
	}
	wanted := "dnsproxy-linux-" + arch + "-" + rel.TagName + ".tar.gz"
	var selected *asset
	for idx := range rel.Assets {
		if rel.Assets[idx].Name == wanted {
			selected = &rel.Assets[idx]
			break
		}
	}
	if selected == nil {
		return "", fmt.Errorf("官方 Release %s 中没有找到 %s", rel.TagName, wanted)
	}
	if selected.Digest == "" && !allowUnverified {
		return "", errors.New("GitHub API 未提供发布资产摘要，拒绝未验证安装；如确认风险可使用 --allow-unverified")
	}
	tmpDir, err := os.MkdirTemp("", "dnsproxy-unlock-install-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)
	archivePath := filepath.Join(tmpDir, selected.Name)
	if err := i.download(ctx, selected.BrowserDownloadURL, archivePath); err != nil {
		return "", err
	}
	if selected.Digest != "" {
		if err := verifyDigest(archivePath, selected.Digest); err != nil {
			return "", err
		}
	}
	extracted := filepath.Join(tmpDir, "dnsproxy")
	if err := extractBinary(archivePath, extracted); err != nil {
		return "", err
	}
	if err := i.Paths.Ensure(); err != nil {
		return "", err
	}
	data, err := os.ReadFile(extracted)
	if err != nil {
		return "", err
	}
	newPath := i.Paths.DNSProxyBinary + ".new"
	if err := os.WriteFile(newPath, data, 0o755); err != nil {
		return "", err
	}
	defer os.Remove(newPath)
	hadCurrent := false
	if _, err := os.Stat(i.Paths.DNSProxyBinary); err == nil {
		hadCurrent = true
		_ = os.Remove(i.Paths.DNSProxyPrevious)
		if err := os.Rename(i.Paths.DNSProxyBinary, i.Paths.DNSProxyPrevious); err != nil {
			return "", err
		}
	}
	if err := os.Rename(newPath, i.Paths.DNSProxyBinary); err != nil {
		if hadCurrent {
			_ = os.Rename(i.Paths.DNSProxyPrevious, i.Paths.DNSProxyBinary)
		}
		return "", err
	}
	return rel.TagName, nil
}

func (i *Installer) Rollback() error {
	if _, err := os.Stat(i.Paths.DNSProxyPrevious); err != nil {
		return errors.New("没有可回滚的 dnsproxy.previous")
	}
	current := i.Paths.DNSProxyBinary + ".rollback-current"
	_ = os.Remove(current)
	if _, err := os.Stat(i.Paths.DNSProxyBinary); err == nil {
		if err := os.Rename(i.Paths.DNSProxyBinary, current); err != nil {
			return err
		}
	}
	if err := os.Rename(i.Paths.DNSProxyPrevious, i.Paths.DNSProxyBinary); err != nil {
		_ = os.Rename(current, i.Paths.DNSProxyBinary)
		return err
	}
	_ = os.Rename(current, i.Paths.DNSProxyPrevious)
	return nil
}

func (i *Installer) getJSON(ctx context.Context, endpoint string, target any) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	req.Header.Set("User-Agent", "dnsproxy-unlock/2")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := i.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub API: %s", resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(target)
}

func (i *Installer) download(ctx context.Context, endpoint, target string) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	req.Header.Set("User-Agent", "dnsproxy-unlock/2")
	resp, err := i.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("下载失败: %s", resp.Status)
	}
	f, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(f, io.LimitReader(resp.Body, 128<<20))
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func verifyDigest(path, digest string) error {
	algorithm, expected, ok := strings.Cut(digest, ":")
	if !ok || algorithm != "sha256" {
		return fmt.Errorf("不支持的发布摘要: %s", digest)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(actual, expected) {
		return fmt.Errorf("SHA256 校验失败: expected=%s actual=%s", expected, actual)
	}
	return nil
}

func extractBinary(archivePath, target string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if header.Typeflag != tar.TypeReg || filepath.Base(filepath.Clean(header.Name)) != "dnsproxy" {
			continue
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, io.LimitReader(tr, 64<<20))
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	return errors.New("压缩包中没有找到 dnsproxy")
}

func releaseArch() (string, error) {
	switch runtime.GOARCH {
	case "amd64", "arm64", "386":
		return runtime.GOARCH, nil
	case "arm":
		arm := os.Getenv("GOARM")
		if arm == "" {
			arm = "7"
		}
		if arm == "6" || arm == "7" {
			return "armv" + arm, nil
		}
	}
	return "", fmt.Errorf("不支持的架构: %s", runtime.GOARCH)
}
