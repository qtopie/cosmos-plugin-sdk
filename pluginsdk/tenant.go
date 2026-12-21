package pluginsdk

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
)

// TenantMode declares how the Cosmos-Star host isolates a plugin across family members.
type TenantMode string

const (
	// TenantModeClusterShared runs a single shared service (e.g., IoT driver, local LLM).
	TenantModeClusterShared TenantMode = "cluster_shared"
	// TenantModeUserScoped runs one process that isolates data per verified X-Cosmos-User-ID.
	TenantModeUserScoped TenantMode = "user_scoped"
	// TenantModePerUserInstance instructs the host to spawn one isolated instance and
	// state directory per user (e.g., wxbot, Telegram bot binding personal accounts).
	TenantModePerUserInstance TenantMode = "per_user_instance"
)

// IsValid reports whether m is a recognized TenantMode.
func (m TenantMode) IsValid() bool {
	switch m {
	case TenantModeClusterShared, TenantModeUserScoped, TenantModePerUserInstance:
		return true
	default:
		return false
	}
}

// Trusted HTTP headers injected by the Cosmos-Star Plugin Gateway after stripping
// any client-supplied values.
const (
	HeaderTenantUserID   = "X-Cosmos-User-ID"
	HeaderTenantFamilyID = "X-Cosmos-Family-ID"
	HeaderTenantUserRole = "X-Cosmos-User-Role"
)

var (
	// ErrTenantRequired is returned when a multi-tenant handler lacks a verified user identity.
	ErrTenantRequired = errors.New("pluginsdk: missing verified tenant user identity")
	// ErrInvalidUserID is returned when a user ID contains unsafe path characters.
	ErrInvalidUserID = errors.New("pluginsdk: invalid tenant user_id")
)

// TenantInfo carries the host-verified caller identity for a plugin invocation.
type TenantInfo struct {
	UserID   string `json:"user_id"`
	FamilyID string `json:"family_id,omitempty"`
	Role     string `json:"role,omitempty"`
}

type tenantCtxKey struct{}

// WithTenant attaches verified TenantInfo to ctx.
func WithTenant(ctx context.Context, info TenantInfo) context.Context {
	return context.WithValue(ctx, tenantCtxKey{}, info)
}

// TenantFromContext extracts TenantInfo from ctx, if present and non-empty.
func TenantFromContext(ctx context.Context) (TenantInfo, bool) {
	if ctx == nil {
		return TenantInfo{}, false
	}
	info, ok := ctx.Value(tenantCtxKey{}).(TenantInfo)
	return info, ok && strings.TrimSpace(info.UserID) != ""
}

// RequireTenant returns verified TenantInfo from ctx or ErrTenantRequired.
func RequireTenant(ctx context.Context) (TenantInfo, error) {
	info, ok := TenantFromContext(ctx)
	if !ok {
		return TenantInfo{}, ErrTenantRequired
	}
	return info, nil
}

// TenantFromHTTPHeader parses host-injected trusted tenant headers from an HTTP request.
func TenantFromHTTPHeader(h http.Header) (TenantInfo, bool) {
	if h == nil {
		return TenantInfo{}, false
	}
	uid := strings.TrimSpace(h.Get(HeaderTenantUserID))
	if uid == "" {
		return TenantInfo{}, false
	}
	return TenantInfo{
		UserID:   uid,
		FamilyID: strings.TrimSpace(h.Get(HeaderTenantFamilyID)),
		Role:     strings.TrimSpace(h.Get(HeaderTenantUserRole)),
	}, true
}

// UserSecretKey builds a per-user secret key in the host secret store (`u:<user_id>/<key>`).
func UserSecretKey(userID, key string) (string, error) {
	if !isSafeTenantID(userID) {
		return "", ErrInvalidUserID
	}
	k := strings.TrimPrefix(strings.TrimSpace(key), "/")
	if k == "" {
		return "", errors.New("pluginsdk: empty secret key")
	}
	return "u:" + strings.TrimSpace(userID) + "/" + k, nil
}

// ClusterSecretKey builds a cluster-shared secret key (`c:<key>`).
func ClusterSecretKey(key string) string {
	return "c:" + strings.TrimPrefix(strings.TrimSpace(key), "c:")
}

// UserStateDir resolves a traversal-safe per-user state directory (<baseDir>/<user_id>).
func UserStateDir(baseDir, userID string) (string, error) {
	if !isSafeTenantID(userID) {
		return "", ErrInvalidUserID
	}
	return filepath.Join(filepath.Clean(baseDir), strings.TrimSpace(userID)), nil
}

func isSafeTenantID(id string) bool {
	s := strings.TrimSpace(id)
	if s == "" || s == "." || s == ".." {
		return false
	}
	if strings.ContainsAny(s, "/\\") {
		return false
	}
	return filepath.Base(s) == s
}
