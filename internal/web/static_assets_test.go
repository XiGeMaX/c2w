package web

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStaticAssetsServeCompressedImmutableVersion(t *testing.T) {
	t.Parallel()

	assets, err := loadStaticAssets()
	if err != nil {
		t.Fatalf("loadStaticAssets() error = %v", err)
	}
	asset := assets.files["app.css"]
	if len(asset.gzipContent) == 0 {
		t.Fatal("app.css was not pre-compressed")
	}

	request := httptest.NewRequest(
		http.MethodGet,
		"/static/app.css?v="+assets.version,
		nil,
	)
	request.Header.Set("Accept-Encoding", "br, gzip;q=0.8")
	response := httptest.NewRecorder()
	assets.serve(response, request)

	result := response.Result()
	defer result.Body.Close()
	if result.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", result.StatusCode)
	}
	if got := result.Header.Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if got := result.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if got := result.Header.Get("Vary"); got != "Accept-Encoding" {
		t.Fatalf("Vary = %q, want Accept-Encoding", got)
	}
	if got := result.Header.Get("ETag"); got != asset.gzipETag {
		t.Fatalf("gzip ETag = %q, want %q", got, asset.gzipETag)
	}

	reader, err := gzip.NewReader(result.Body)
	if err != nil {
		t.Fatalf("gzip.NewReader() error = %v", err)
	}
	decoded, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("reading compressed asset: %v", err)
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("closing gzip reader: %v", err)
	}
	if !bytes.Equal(decoded, asset.content) {
		t.Fatal("compressed asset does not decode to the embedded content")
	}

	request = httptest.NewRequest(
		http.MethodGet,
		"/static/app.css?v="+assets.version,
		nil,
	)
	request.Header.Set("If-None-Match", asset.etag)
	response = httptest.NewRecorder()
	assets.serve(response, request)
	if response.Code != http.StatusNotModified {
		t.Fatalf("revalidation status = %d, want 304", response.Code)
	}
}

func TestStaticAssetsWithoutVersionRevalidate(t *testing.T) {
	t.Parallel()

	assets, err := loadStaticAssets()
	if err != nil {
		t.Fatalf("loadStaticAssets() error = %v", err)
	}

	request := httptest.NewRequest(http.MethodGet, "/static/app.js", nil)
	response := httptest.NewRecorder()
	assets.serve(response, request)

	if got := response.Header().Get("Cache-Control"); got != "public, max-age=300" {
		t.Fatalf("Cache-Control = %q, want revalidation cache", got)
	}
}

func TestAcceptsGzip(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		header string
		want   bool
	}{
		{name: "missing", header: "", want: false},
		{name: "plain", header: "gzip", want: true},
		{name: "weighted", header: "br, gzip;q=0.7", want: true},
		{name: "disabled integer", header: "gzip;q=0", want: false},
		{name: "disabled decimal", header: "gzip;q=0.00", want: false},
		{name: "invalid quality", header: "gzip;q=nope", want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := acceptsGzip(test.header); got != test.want {
				t.Fatalf("acceptsGzip(%q) = %t, want %t", test.header, got, test.want)
			}
		})
	}
}
