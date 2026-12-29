package transport

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseRetryAfterOverflowClamped(t *testing.T) {
	d := parseRetryAfter("9223372036854775807")
	if d != maxRetryAfterSecs*time.Second {
		t.Fatalf("expected clamped %s, got %s", maxRetryAfterSecs*time.Second, d)
	}
	if d := parseRetryAfter("-5"); d != 0 {
		t.Fatalf("expected negative Retry-After -> 0, got %s", d)
	}
}

func TestLooksLikeHTMLHandlesLowercaseAndBOM(t *testing.T) {
	bomDoc := append([]byte{0xEF, 0xBB, 0xBF}, []byte("  <!doctype html><html></html>")...)
	if !looksLikeHTML("application/json", bomDoc) {
		t.Fatalf("expected BOM + lowercase doctype to be detected as HTML WAF page")
	}
	if looksLikeHTML("application/json", []byte(`{"ok":true}`)) {
		t.Fatalf("valid JSON misclassified as HTML")
	}
}

func TestHTTPClientBlocksCrossHostRedirectAndSizeCap(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"evil":true}`))
	}))
	defer other.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redir":
			http.Redirect(w, r, other.URL, http.StatusFound)
		case "/big":
			_, _ = w.Write([]byte(strings.Repeat("a", 4096)))
		}
	}))
	defer srv.Close()

	cli := NewHTTPClient(2*time.Second, 2048, "test", 4, WithAllowedOrigin(srv.URL))
	defer cli.Close()

	if _, err := cli.FetchJSON(context.Background(), srv.URL+"/redir", nil); err == nil {
		t.Fatalf("expected cross-host redirect to be blocked")
	}
	if _, err := cli.FetchJSON(context.Background(), srv.URL+"/big", nil); err == nil {
		t.Fatalf("expected oversized response rejected")
	}
	if _, err := cli.FetchJSON(context.Background(), other.URL, nil); err == nil {
		t.Fatalf("expected request outside allowed origin rejected")
	}
}

func TestClassifyTransportErrPreservesCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := classifyTransportErr(ctx, "http://x", "read", errors.New("eof")); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled preserved, got %v", err)
	}
}
