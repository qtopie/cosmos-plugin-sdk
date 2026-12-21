package pluginsdk

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"testing"
)

func TestTenantMode_IsValid(t *testing.T) {
	for _, m := range []TenantMode{TenantModeClusterShared, TenantModeUserScoped, TenantModePerUserInstance} {
		if !m.IsValid() {
			t.Fatalf("expected valid TenantMode %q", m)
		}
	}
	if TenantMode("invalid").IsValid() {
		t.Fatal("expected invalid TenantMode rejected")
	}
}

func TestTenantContextAndHeaders(t *testing.T) {
	if _, err := RequireTenant(context.Background()); !errors.Is(err, ErrTenantRequired) {
		t.Fatalf("expected ErrTenantRequired, got %v", err)
	}

	ctx := WithTenant(context.Background(), TenantInfo{UserID: "bob", FamilyID: "fam-home", Role: "member"})
	info, err := RequireTenant(ctx)
	if err != nil || info.UserID != "bob" || info.FamilyID != "fam-home" || info.Role != "member" {
		t.Fatalf("unexpected TenantInfo: %+v err=%v", info, err)
	}

	h := http.Header{}
	h.Set(HeaderTenantUserID, "alice")
	h.Set(HeaderTenantFamilyID, "fam-home")
	h.Set(HeaderTenantUserRole, "owner")
	hi, ok := TenantFromHTTPHeader(h)
	if !ok || hi.UserID != "alice" || hi.Role != "owner" {
		t.Fatalf("unexpected header tenant: %+v ok=%v", hi, ok)
	}
}

func TestTenantSecretKeyAndStateDir(t *testing.T) {
	k, err := UserSecretKey("bob", "openai_key")
	if err != nil || k != "u:bob/openai_key" {
		t.Fatalf("unexpected user secret key: %q err=%v", k, err)
	}
	if _, err := UserSecretKey("../alice", "openai_key"); !errors.Is(err, ErrInvalidUserID) {
		t.Fatalf("expected ErrInvalidUserID for traversal userID, got %v", err)
	}
	if ck := ClusterSecretKey("p2p_token"); ck != "c:p2p_token" {
		t.Fatalf("unexpected cluster secret key: %q", ck)
	}

	dir, err := UserStateDir("/data/wxbot", "bob")
	if err != nil || dir != filepath.Join("/data/wxbot", "bob") {
		t.Fatalf("unexpected state dir: %q err=%v", dir, err)
	}
	if _, err := UserStateDir("/data/wxbot", "../alice"); !errors.Is(err, ErrInvalidUserID) {
		t.Fatalf("expected ErrInvalidUserID for traversal dir, got %v", err)
	}
}
