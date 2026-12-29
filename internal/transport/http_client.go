package transport

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Altafhossain72/go-catalog-crawler/internal/domain"
)

const (
	maxRedirects       = 5
	maxRetryAfterSecs  = 300
	htmlSniffLimitByte = 512
)

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// HTTPClient is a hardened net/http client engineered to prevent SSRF, redirect
// downgrades, connection leaks, goroutine hangs, and memory exhaustion.
type HTTPClient struct {
	client           *http.Client
	transport        *http.Transport
	userAgent        string
	maxResponseBytes int64
	allowedHost      string
	allowLoopback    bool
}

// HTTPOption configures optional HTTPClient security policies.
type HTTPOption func(*HTTPClient)

// WithAllowedOrigin restricts requests and redirects to baseURL's host and enforces
// HTTPS + non-private IP dialing for non-loopback targets.
func WithAllowedOrigin(baseURL string) HTTPOption {
	return func(c *HTTPClient) {
		u, err := url.Parse(baseURL)
		if err != nil {
			return
		}
		host := strings.ToLower(u.Hostname())
		c.allowedHost = strings.ToLower(u.Host)
		c.allowLoopback = isLoopbackHost(host)
	}
}

// NewHTTPClient creates a pooled HTTP/2-capable client with strict timeouts, body caps,
// redirect validation, and dial-time private-IP SSRF protection.
func NewHTTPClient(timeout time.Duration, maxResponseBytes int64, userAgent string, maxIdleConns int, opts ...HTTPOption) *HTTPClient {
	if maxIdleConns <= 0 {
		maxIdleConns = 16
	}
	hc := &HTTPClient{
		userAgent:        userAgent,
		maxResponseBytes: maxResponseBytes,
	}
	for _, opt := range opts {
		opt(hc)
	}

	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	if !hc.allowLoopback {
		dialer.Control = blockPrivateIPs
	}

	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          maxIdleConns,
		MaxIdleConnsPerHost:   maxIdleConns,
		MaxConnsPerHost:       maxIdleConns,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: timeout,
		ExpectContinueTimeout: 1 * time.Second,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
		},
	}
	hc.transport = tr
	hc.client = &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			host := strings.ToLower(req.URL.Host)
			if !hc.allowLoopback && req.URL.Scheme != "https" {
				return fmt.Errorf("refusing redirect downgrade to scheme %q", req.URL.Scheme)
			}
			if hc.allowedHost != "" && host != hc.allowedHost {
				return fmt.Errorf("refusing cross-origin redirect to %q", host)
			}
			// Scrub potentially sensitive headers on any redirect.
			if len(via) > 0 && !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
				req.Header.Del("Authorization")
				req.Header.Del("Cookie")
			}
			return nil
		},
	}
	return hc
}

// FetchJSON performs a bounded GET request, drains unread bytes to preserve HTTP keep-alive
// pooling, enforces maxResponseBytes against decompression bombs, and classifies HTTP failures.
func (c *HTTPClient) FetchJSON(ctx context.Context, rawURL string, headers map[string]string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, domain.NewError(domain.ErrClassNonRetryable, rawURL, "parse request URL", err)
	}
	if !c.allowLoopback && u.Scheme != "https" {
		return nil, domain.NewError(domain.ErrClassNonRetryable, rawURL, "refusing non-HTTPS request", nil)
	}
	if c.allowedHost != "" && !strings.EqualFold(u.Host, c.allowedHost) {
		return nil, domain.NewError(domain.ErrClassNonRetryable, rawURL, "request origin outside allowed origin", nil)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, domain.NewError(domain.ErrClassNonRetryable, rawURL, "build HTTP request", err)
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "ja-JP,ja;q=0.9,en-US;q=0.8,en;q=0.7")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, classifyTransportErr(ctx, rawURL, "network transport failure", err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"))
		return nil, domain.ClassifyHTTPStatus(resp.StatusCode, rawURL, retryAfter)
	}

	limited := io.LimitReader(resp.Body, c.maxResponseBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, classifyTransportErr(ctx, rawURL, "read response body", err)
	}
	if int64(len(body)) > c.maxResponseBytes {
		return nil, domain.NewError(domain.ErrClassSizeExceeded, rawURL, "response exceeded maxResponseBytes", nil)
	}

	if looksLikeHTML(resp.Header.Get("Content-Type"), body) {
		return nil, domain.NewError(domain.ErrClassBlocked, rawURL, "received HTML page instead of JSON (possible WAF challenge)", nil)
	}

	return body, nil
}

// Close releases idle pooled connections cleanly.
func (c *HTTPClient) Close() error {
	c.transport.CloseIdleConnections()
	return nil
}

func classifyTransportErr(ctx context.Context, rawURL, msg string, err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return domain.NewError(domain.ErrClassTimeout, rawURL, "request deadline exceeded", err)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return domain.NewError(domain.ErrClassTimeout, rawURL, "network timeout", err)
	}
	return domain.NewError(domain.ErrClassRetryable, rawURL, msg, err)
}

// looksLikeHTML detects HTML WAF interstitials with zero full-body allocations,
// handling UTF-8 BOMs and lowercase HTML5 <!doctype html>.
func looksLikeHTML(contentType string, body []byte) bool {
	if strings.Contains(strings.ToLower(contentType), "text/html") {
		return true
	}
	n := min(len(body), htmlSniffLimitByte)
	sniff := bytes.TrimSpace(bytes.TrimPrefix(bytes.TrimSpace(body[:n]), utf8BOM))
	if len(sniff) >= 9 && bytes.EqualFold(sniff[:9], []byte("<!doctype")) {
		return true
	}
	if len(sniff) >= 5 && bytes.EqualFold(sniff[:5], []byte("<html")) {
		return true
	}
	return false
}

// parseRetryAfter safely parses delta-seconds or HTTP-date with overflow clamping.
func parseRetryAfter(raw string) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if secs, err := strconv.Atoi(raw); err == nil {
		if secs <= 0 {
			return 0
		}
		if secs > maxRetryAfterSecs {
			secs = maxRetryAfterSecs
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(raw); err == nil {
		d := time.Until(t)
		if d <= 0 {
			return 0
		}
		maxD := maxRetryAfterSecs * time.Second
		if d > maxD {
			return maxD
		}
		return d
	}
	return 0
}

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// blockPrivateIPs mitigates SSRF and DNS-rebinding attacks to loopback, link-local
// (incl. 169.254.169.254 cloud metadata), RFC1918 private, or multicast ranges.
func blockPrivateIPs(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("invalid dial address %q: %w", address, err)
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return nil
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return fmt.Errorf("SSRF guard blocked dial to non-public IP %s", ip.String())
	}
	return nil
}
