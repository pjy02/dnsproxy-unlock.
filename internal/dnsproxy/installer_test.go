package dnsproxy

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"testing"

	"github.com/pjy02/dnsproxy-unlock/internal/paths"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func TestInstallLatestVerifiesAndKeepsPrevious(t *testing.T) {
	arch, err := releaseArch()
	if err != nil {
		t.Skip(err)
	}
	archive := testArchive(t, []byte("new dnsproxy"))
	digest := sha256.Sum256(archive)
	assetName := "dnsproxy-linux-" + arch + "-v1.2.3.tar.gz"
	releaseJSON := fmt.Sprintf(`{"tag_name":"v1.2.3","assets":[{"name":%q,"browser_download_url":"https://example.test/archive","digest":"sha256:%x"}]}`, assetName, digest)
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		body := []byte(releaseJSON)
		if request.URL.String() == "https://example.test/archive" {
			body = archive
		}
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(bytes.NewReader(body)), Header: make(http.Header)}, nil
	})}
	p := paths.WithRoot(t.TempDir())
	if err := p.Ensure(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.DNSProxyBinary, []byte("old dnsproxy"), 0o755); err != nil {
		t.Fatal(err)
	}
	installer := &Installer{Paths: p, Client: client}
	if version, err := installer.InstallLatest(context.Background(), false); err != nil || version != "v1.2.3" {
		t.Fatalf("InstallLatest version=%q err=%v", version, err)
	}
	current, _ := os.ReadFile(p.DNSProxyBinary)
	previous, _ := os.ReadFile(p.DNSProxyPrevious)
	if string(current) != "new dnsproxy" || string(previous) != "old dnsproxy" {
		t.Fatalf("unexpected current=%q previous=%q", current, previous)
	}
}

func testArchive(t *testing.T, content []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	tw := tar.NewWriter(gz)
	header := &tar.Header{Name: "linux-test/dnsproxy", Mode: 0o755, Size: int64(len(content))}
	if err := tw.WriteHeader(header); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}
