package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
)

type staticAsset struct {
	content     []byte
	gzipContent []byte
	contentType string
	etag        string
	gzipETag    string
}

type staticAssets struct {
	files   map[string]staticAsset
	version string
}

func loadStaticAssets() (staticAssets, error) {
	assets := staticAssets{
		files: make(map[string]staticAsset),
	}
	versionHash := sha256.New()

	err := fs.WalkDir(staticFS, "static", func(filePath string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}

		content, err := fs.ReadFile(staticFS, filePath)
		if err != nil {
			return fmt.Errorf("reading embedded asset %s: %w", filePath, err)
		}

		name := strings.TrimPrefix(filePath, "static/")
		contentType := mime.TypeByExtension(path.Ext(name))
		if contentType == "" {
			contentType = http.DetectContentType(content)
		}

		digest := contentDigest(content)
		contentETag := `"` + digest + `"`
		asset := staticAsset{
			content:     content,
			contentType: contentType,
			etag:        contentETag,
		}
		if compressible(contentType) {
			compressed, err := gzipBytes(content)
			if err != nil {
				return fmt.Errorf("compressing embedded asset %s: %w", filePath, err)
			}
			if len(compressed) < len(content) {
				asset.gzipContent = compressed
				asset.gzipETag = `"` + digest + `-gzip"`
			}
		}
		assets.files[name] = asset

		_, _ = versionHash.Write([]byte(name))
		_, _ = versionHash.Write([]byte{0})
		_, _ = versionHash.Write(content)
		return nil
	})
	if err != nil {
		return staticAssets{}, err
	}

	assets.version = hex.EncodeToString(versionHash.Sum(nil)[:6])
	return assets, nil
}

func (a staticAssets) serve(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/static/")
	asset, ok := a.files[name]
	if !ok {
		http.NotFound(w, r)
		return
	}

	useGzip := len(asset.gzipContent) > 0 && acceptsGzip(r.Header.Get("Accept-Encoding"))
	etag := asset.etag
	if useGzip {
		etag = asset.gzipETag
	}

	w.Header().Set("Content-Type", asset.contentType)
	w.Header().Set("ETag", etag)
	w.Header().Set("Vary", "Accept-Encoding")
	if r.URL.Query().Get("v") == a.version {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=300")
	}

	if matchesETag(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	content := asset.content
	if useGzip {
		content = asset.gzipContent
		w.Header().Set("Content-Encoding", "gzip")
	}

	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(content)))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(content)
}

func gzipBytes(content []byte) ([]byte, error) {
	var output bytes.Buffer
	writer, err := gzip.NewWriterLevel(&output, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := writer.Write(content); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func contentDigest(content []byte) string {
	digest := sha256.Sum256(content)
	return hex.EncodeToString(digest[:])
}

func compressible(contentType string) bool {
	contentType = strings.ToLower(contentType)
	return strings.HasPrefix(contentType, "text/") ||
		strings.Contains(contentType, "javascript") ||
		strings.Contains(contentType, "json") ||
		strings.Contains(contentType, "svg")
}

func acceptsGzip(header string) bool {
	for _, value := range strings.Split(header, ",") {
		parts := strings.SplitN(strings.TrimSpace(value), ";", 2)
		if !strings.EqualFold(parts[0], "gzip") {
			continue
		}
		if len(parts) == 1 {
			return true
		}

		quality := 1.0
		for _, parameter := range strings.Split(parts[1], ";") {
			key, rawValue, found := strings.Cut(strings.TrimSpace(parameter), "=")
			if !found || !strings.EqualFold(key, "q") {
				continue
			}
			parsed, err := strconv.ParseFloat(strings.TrimSpace(rawValue), 64)
			if err != nil {
				return false
			}
			quality = parsed
			break
		}
		return quality > 0
	}
	return false
}

func matchesETag(header, etag string) bool {
	for _, value := range strings.Split(header, ",") {
		value = strings.TrimSpace(value)
		if value == "*" || value == etag || value == "W/"+etag {
			return true
		}
	}
	return false
}
