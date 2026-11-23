// Package mcpserver exposes the application's data and administration
// workflows through the Model Context Protocol.
package mcpserver

import (
	"context"
	"log/slog"
	"time"

	dutyattendance "github.com/zhenbo/duty-attendance"
	"github.com/zhenbo/duty-attendance/internal/domain"
	"github.com/zhenbo/duty-attendance/internal/store"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const serverVersion = "1.0.0"

// Service owns the immutable MCP server variants for each permission tier.
type Service struct {
	store     *store.Store
	logger    *slog.Logger
	now       func() time.Time
	documents *documentIndex
	servers   map[domain.MCPPermissionTier]*mcp.Server
}

// New builds one MCP server per permission tier. Each server only registers
// tools the corresponding token is allowed to discover.
func New(persistence *store.Store, logger *slog.Logger) (*Service, error) {
	documents, err := loadDocuments(dutyattendance.DocsFS)
	if err != nil {
		return nil, err
	}
	service := &Service{
		store:     persistence,
		logger:    logger,
		now:       time.Now,
		documents: documents,
		servers:   make(map[domain.MCPPermissionTier]*mcp.Server, 3),
	}
	for _, tier := range []domain.MCPPermissionTier{
		domain.MCPPermissionBasic,
		domain.MCPPermissionAdvanced,
		domain.MCPPermissionFull,
	} {
		service.servers[tier] = service.newServer(tier)
	}
	return service, nil
}

// Server returns the tool catalog for one authenticated permission tier.
func (s *Service) Server(tier domain.MCPPermissionTier) *mcp.Server {
	return s.servers[tier]
}

func (s *Service) newServer(tier domain.MCPPermissionTier) *mcp.Server {
	server := mcp.NewServer(
		&mcp.Implementation{Name: "duty-attendance", Version: serverVersion},
		&mcp.ServerOptions{
			Instructions: "Use the attendance_ tools for duty-attendance data. " +
				"Before creating or appending cycles, read attendance://docs/guides/agent-cycle-creation.md. " +
				"Published cycles are immutable: append a replacement instead of editing history. " +
				"Every write requires a stable idempotency_key reused only for retries of the same intent. " +
				"Before destructive full-tier operations, confirm a current backup and explain any session invalidation. " +
				"Never expose access codes, tokens, cookies, or personal attendance data in reports.",
			SetCacheable: func(_ context.Context, _ mcp.Request, cache *mcp.Cacheable) {
				cache.TTLMs = 0
				cache.CacheScope = "private"
			},
		},
	)

	s.addDocumentResources(server)
	s.addReadTools(server)
	if tier == domain.MCPPermissionAdvanced || tier == domain.MCPPermissionFull {
		s.addAdvancedTools(server)
	}
	if tier == domain.MCPPermissionFull {
		s.addFullTools(server)
	}
	return server
}

func boolPointer(value bool) *bool {
	return &value
}

func readOnlyAnnotations(title string) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		Title:         title,
		ReadOnlyHint:  true,
		OpenWorldHint: boolPointer(false),
	}
}

func additiveAnnotations(title string, idempotent bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		Title:           title,
		DestructiveHint: boolPointer(false),
		IdempotentHint:  idempotent,
		OpenWorldHint:   boolPointer(false),
	}
}

func destructiveAnnotations(title string, idempotent bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		Title:           title,
		DestructiveHint: boolPointer(true),
		IdempotentHint:  idempotent,
		OpenWorldHint:   boolPointer(false),
	}
}
