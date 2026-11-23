package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	docsResourcePrefix = "attendance://docs/"
	maxDocumentBytes   = 512 << 10
)

type document struct {
	Path        string
	URI         string
	Title       string
	Description string
	Content     string
	Size        int64
	SHA256      string
}

type documentIndex struct {
	ordered []document
	byPath  map[string]document
}

func loadDocuments(source fs.FS) (*documentIndex, error) {
	root, err := fs.Sub(source, "docs")
	if err != nil {
		return nil, fmt.Errorf("opening embedded docs: %w", err)
	}

	index := &documentIndex{byPath: make(map[string]document)}
	err = fs.WalkDir(root, ".", func(currentPath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".md") {
			return nil
		}

		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("reading document metadata %s: %w", currentPath, err)
		}
		if info.Size() > maxDocumentBytes {
			return fmt.Errorf("document %s exceeds %d bytes", currentPath, maxDocumentBytes)
		}
		content, err := fs.ReadFile(root, currentPath)
		if err != nil {
			return fmt.Errorf("reading document %s: %w", currentPath, err)
		}
		if !utf8.Valid(content) {
			return fmt.Errorf("document %s is not valid UTF-8", currentPath)
		}

		normalized := path.Clean(filepathSlash(currentPath))
		if normalized == "." || strings.HasPrefix(normalized, "../") {
			return fmt.Errorf("invalid embedded document path %s", currentPath)
		}
		digest := sha256.Sum256(content)
		doc := document{
			Path:        normalized,
			URI:         docsResourcePrefix + normalized,
			Title:       markdownTitle(content, normalized),
			Description: markdownDescription(content),
			Content:     string(content),
			Size:        info.Size(),
			SHA256:      hex.EncodeToString(digest[:]),
		}
		index.ordered = append(index.ordered, doc)
		index.byPath[normalized] = doc
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("indexing embedded docs: %w", err)
	}
	sort.Slice(index.ordered, func(i, j int) bool {
		return index.ordered[i].Path < index.ordered[j].Path
	})
	return index, nil
}

func (d *documentIndex) read(documentPath string) (document, error) {
	normalized := path.Clean(strings.TrimSpace(filepathSlash(documentPath)))
	normalized = strings.TrimPrefix(normalized, "/")
	if normalized == "." || normalized == "" || strings.HasPrefix(normalized, "../") {
		return document{}, errors.New("document path must be relative to docs")
	}
	doc, ok := d.byPath[normalized]
	if !ok {
		return document{}, fmt.Errorf("document %q was not found", normalized)
	}
	return doc, nil
}

func (s *Service) addDocumentResources(server *mcp.Server) {
	for _, item := range s.documents.ordered {
		doc := item
		server.AddResource(&mcp.Resource{
			URI:         doc.URI,
			Name:        doc.Path,
			Title:       doc.Title,
			Description: doc.Description,
			MIMEType:    "text/markdown",
			Size:        doc.Size,
			Annotations: &mcp.Annotations{
				Audience: []mcp.Role{"assistant", "user"},
				Priority: 0.8,
			},
		}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			if req.Params.URI != doc.URI {
				return nil, mcp.ResourceNotFoundError(req.Params.URI)
			}
			return &mcp.ReadResourceResult{
				Contents: []*mcp.ResourceContents{{
					URI:      doc.URI,
					MIMEType: "text/markdown",
					Text:     doc.Content,
				}},
			}, nil
		})
	}
}

func markdownTitle(content []byte, fallback string) string {
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "# "))
		}
	}
	return fallback
}

func markdownDescription(content []byte) string {
	lines := strings.Split(string(content), "\n")
	seenTitle := false
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "- 文档类型：") ||
			strings.HasPrefix(line, "- 适用对象：") ||
			strings.HasPrefix(line, "- 状态：") ||
			strings.HasPrefix(line, "- 最后更新：") {
			continue
		}
		if strings.HasPrefix(line, "# ") {
			if seenTitle {
				break
			}
			seenTitle = true
			continue
		}
		if seenTitle {
			return line
		}
	}
	return ""
}

func filepathSlash(value string) string {
	return strings.ReplaceAll(value, "\\", "/")
}
