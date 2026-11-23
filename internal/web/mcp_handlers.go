package web

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/zhenbo/duty-attendance/internal/auth"
	"github.com/zhenbo/duty-attendance/internal/domain"
	"github.com/zhenbo/duty-attendance/internal/mcpserver"
	"github.com/zhenbo/duty-attendance/internal/store"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpTierContextKey struct{}

func newMCPHTTPHandler(service *mcpserver.Service) http.Handler {
	return mcp.NewStreamableHTTPHandler(
		func(request *http.Request) *mcp.Server {
			tier, _ := request.Context().Value(mcpTierContextKey{}).(domain.MCPPermissionTier)
			return service.Server(tier)
		},
		&mcp.StreamableHTTPOptions{
			Stateless:                    true,
			JSONResponse:                 true,
			MaxRequestBodyBytes:          4 << 20,
			PropagateRequestCancellation: true,
		},
	)
}

func (s *Server) authenticateMCP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if err := validateSameOrigin(r); err != nil {
			writeJSONError(w, http.StatusForbidden, "请求来源不受信任")
			return
		}

		token, ok := bearerToken(r.Header.Get("Authorization"))
		if !ok {
			s.rejectMCPAuthentication(w, r, "缺少 MCP Bearer token")
			return
		}
		settings, err := s.store.AuthenticateMCPToken(r.Context(), auth.HashToken(token))
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				s.logger.WarnContext(r.Context(), "MCP authentication failed", "error", err)
			}
			s.rejectMCPAuthentication(w, r, "MCP 未启用或 token 无效")
			return
		}

		s.limiter.Reset(clientKey(r, "mcp"))
		ctx := context.WithValue(r.Context(), mcpTierContextKey{}, settings.Permission)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) rejectMCPAuthentication(
	w http.ResponseWriter,
	r *http.Request,
	message string,
) {
	if !s.limiter.Allow(clientKey(r, "mcp"), s.now()) {
		w.Header().Set("Retry-After", "600")
		writeJSONError(w, http.StatusTooManyRequests, "MCP 认证尝试过多，请稍后重试")
		return
	}
	w.Header().Set("WWW-Authenticate", `Bearer realm="c2w-mcp"`)
	writeJSONError(w, http.StatusUnauthorized, message)
}

func bearerToken(header string) (string, bool) {
	parts := strings.Fields(header)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
		return "", false
	}
	return parts[1], true
}
