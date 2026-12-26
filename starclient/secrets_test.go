package starclient

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type secretMockRT func(req *http.Request) (*http.Response, error)

func (f secretMockRT) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestSPEC_STARCLIENT_008_SecretsLoadStore(t *testing.T) {
	ctx := context.Background()

	// 1. MockClient Secrets Load/Store
	mockCli := NewMockClient()
	sec := mockCli.Secrets()
	if _, err := sec.Load(ctx, "missing"); !errors.Is(err, ErrSecretNotFound) {
		t.Fatalf("expected ErrSecretNotFound, got %v", err)
	}
	if err := sec.Store(ctx, "bh_pass", "s3cr3t"); err != nil {
		t.Fatalf("MockClient Store failed: %v", err)
	}
	val, err := sec.Load(ctx, "bh_pass")
	if err != nil || val != "s3cr3t" {
		t.Fatalf("MockClient Load mismatch: val=%q err=%v", val, err)
	}

	// 2. Wire SecretStore over HTTP RoundTripper
	stored := map[string]string{}
	rt := secretMockRT(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1.0/secrets/cosmos-secrets/"):
			key := strings.TrimPrefix(r.URL.Path, "/v1.0/secrets/cosmos-secrets/")
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			stored[key] = body["value"]
			return &http.Response{
				StatusCode: http.StatusNoContent,
				Body:       io.NopCloser(strings.NewReader("")),
			}, nil
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1.0/secrets/cosmos-secrets/"):
			key := strings.TrimPrefix(r.URL.Path, "/v1.0/secrets/cosmos-secrets/")
			v, ok := stored[key]
			if !ok {
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Body:       io.NopCloser(strings.NewReader("")),
				}, nil
			}
			respBytes, _ := json.Marshal(map[string]string{key: v})
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(string(respBytes))),
			}, nil
		default:
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Body:       io.NopCloser(strings.NewReader("")),
			}, nil
		}
	})

	wireCli := NewClient(WithTransport(rt))
	wireSec := wireCli.Secrets()
	if err := wireSec.Store(ctx, "blackhole_cfg", `{"base_url":"http://drive.home.arpa"}`); err != nil {
		t.Fatalf("wire Store failed: %v", err)
	}
	got, err := wireSec.Load(ctx, "blackhole_cfg")
	if err != nil || got != `{"base_url":"http://drive.home.arpa"}` {
		t.Fatalf("wire Load mismatch: got=%q err=%v", got, err)
	}
}

func TestSPEC_STARCLIENT_009_SecretsStoreFallbackToInvoke(t *testing.T) {
	ctx := context.Background()

	// 1. 405 on POST /v1.0/secrets/... falls back to POST /v1.0/invoke/cosmos-star/method/SetSecret
	var gotPayload map[string]any
	rt := secretMockRT(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1.0/secrets/cosmos-secrets/k1":
			return &http.Response{
				StatusCode: http.StatusMethodNotAllowed,
				Body:       io.NopCloser(strings.NewReader("method not allowed")),
			}, nil
		case r.Method == http.MethodPost && r.URL.Path == "/v1.0/invoke/cosmos-star/method/SetSecret":
			if err := json.NewDecoder(r.Body).Decode(&gotPayload); err != nil {
				t.Fatalf("decode invoke payload: %v", err)
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true,"key":"k1"}`)),
			}, nil
		default:
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Body:       io.NopCloser(strings.NewReader("")),
			}, nil
		}
	})

	cli := NewClient(WithTransport(rt))
	if err := cli.Secrets().Store(ctx, "k1", "val-1"); err != nil {
		t.Fatalf("fallback Store failed: %v", err)
	}
	if gotPayload["key"] != "k1" || gotPayload["value"] != "val-1" || gotPayload["sensitivity"] != "S3" {
		t.Fatalf("unexpected SetSecret payload: %+v", gotPayload)
	}

	// 2. HTTP 200 with {"error":"permission denied"} must return error
	errRT := secretMockRT(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v1.0/secrets/cosmos-secrets/k2" {
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Body:       io.NopCloser(strings.NewReader("")),
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"error":"permission denied"}`)),
		}, nil
	})

	errCli := NewClient(WithTransport(errRT))
	err := errCli.Secrets().Store(ctx, "k2", "val-2")
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("expected permission denied error, got %v", err)
	}
}
