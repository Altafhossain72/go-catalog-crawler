package export

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Altafhossain72/go-catalog-crawler/internal/domain"
)

const (
	maxThumbBytes      = 128 * 1024       // 128 KiB hard cap per thumbnail (real 160x160 JPEGs are ~3 KB)
	maxTotalThumbBytes = 16 * 1024 * 1024 // 16 MiB total in-memory budget across one export batch
	maxThumbDimension  = 2048             // reject absurd declared pixel dimensions
	thumbFetchTimeout  = 10 * time.Second
	MaxEmbedThumbnails = 500 // safety cap: never embed images into huge production exports
)

var adidasResizeRe = regexp.MustCompile(`^(https://assets\.adidas\.com/images/)w_\d+[^/]*/`)

// Thumbnail holds verified image bytes kept purely in memory (zero VM disk footprint).
type Thumbnail struct {
	Data []byte
	Ext  string // ".jpg" or ".png"
}

// CloudinaryThumbURL rewrites assets.adidas.com resize transforms into a crisp 160x160
// square JPEG padded on white so Excel previews stay uniform (~3 KB/image) with zero cropping.
func CloudinaryThumbURL(raw string) string {
	u := strings.TrimSpace(raw)
	if !strings.HasPrefix(u, "https://assets.adidas.com/images/") {
		return u
	}
	return adidasResizeRe.ReplaceAllString(u, "${1}w_160,h_160,c_pad,b_white,f_jpg,q_75/")
}

// FetchProductThumbnails downloads verified product thumbnails purely in memory from the
// explicitly allowlisted HTTPS CDN hosts (no local disk cache, preventing unbounded VM disk growth).
// Deduplicates identical URLs across products and enforces both per-image (128 KiB) and total
// batch (16 MiB) memory caps. Returns (nil, 0, true) when len(products) > MaxEmbedThumbnails.
func FetchProductThumbnails(ctx context.Context, products []domain.ProductRecord, workers int, allowedHosts []string) (thumbs map[string]Thumbnail, failedCount int, skippedByCap bool) {
	if len(products) > MaxEmbedThumbnails {
		return nil, 0, true
	}
	allowSet := buildHostAllowlist(allowedHosts)
	if len(allowSet) == 0 {
		return nil, 0, false
	}
	if workers <= 0 {
		workers = 6
	}
	if workers > 16 {
		workers = 16
	}

	client := &http.Client{
		Timeout: thumbFetchTimeout,
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			ForceAttemptHTTP2:     true,
			TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: thumbFetchTimeout,
			MaxIdleConns:          workers * 2,
			MaxIdleConnsPerHost:   workers * 2,
			MaxConnsPerHost:       workers * 2,
			IdleConnTimeout:       30 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many image redirects")
			}
			if !isAllowedImageURL(req.URL.String(), allowSet) {
				return fmt.Errorf("disallowed image redirect target: %s", req.URL.String())
			}
			return nil
		},
	}
	defer client.CloseIdleConnections()

	// Deduplicate by normalized thumbnail URL so shared imagery fetches once and shares one slice.
	byURL := make(map[string][]string, len(products))
	for _, p := range products {
		if !isAllowedImageURL(p.PrimaryImageURL, allowSet) {
			continue
		}
		tu := CloudinaryThumbURL(p.PrimaryImageURL)
		byURL[tu] = append(byURL[tu], p.ProductID)
	}

	type job struct {
		url  string
		pids []string
	}
	jobs := make(chan job, len(byURL))
	for u, pids := range byURL {
		jobs <- job{url: u, pids: pids}
	}
	close(jobs)

	out := make(map[string]Thumbnail, len(products))
	var mu sync.Mutex
	var failed atomic.Int64
	var totalBytes atomic.Int64
	var wg sync.WaitGroup

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				if ctx.Err() != nil {
					return
				}
				thumb, err := fetchThumb(ctx, client, j.url)
				if err != nil {
					failed.Add(int64(len(j.pids)))
					continue
				}
				if totalBytes.Add(int64(len(thumb.Data))) > maxTotalThumbBytes {
					totalBytes.Add(-int64(len(thumb.Data)))
					failed.Add(int64(len(j.pids)))
					continue
				}
				mu.Lock()
				for _, pid := range j.pids {
					out[pid] = thumb
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return out, int(failed.Load()), false
}

func buildHostAllowlist(hosts []string) map[string]struct{} {
	set := make(map[string]struct{}, len(hosts))
	for _, h := range hosts {
		if t := strings.ToLower(strings.TrimSpace(h)); t != "" {
			set[t] = struct{}{}
		}
	}
	return set
}

// isAllowedImageURL enforces https:// with no userinfo and exact host match (rejects non-443 ports).
func isAllowedImageURL(raw string, allowSet map[string]struct{}) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	_, ok := allowSet[strings.ToLower(u.Host)]
	return ok
}

func fetchThumb(ctx context.Context, client *http.Client, rawURL string) (Thumbnail, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Thumbnail{}, err
	}
	req.Header.Set("Accept", "image/jpeg,image/png")

	resp, err := client.Do(req)
	if err != nil {
		return Thumbnail{}, err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 16*1024))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return Thumbnail{}, fmt.Errorf("image status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxThumbBytes+1))
	if err != nil {
		return Thumbnail{}, err
	}
	if len(data) > maxThumbBytes {
		return Thumbnail{}, errors.New("thumbnail exceeded size cap")
	}
	ext, ok := validateImageBytes(data)
	if !ok {
		return Thumbnail{}, errors.New("unsupported or invalid image payload")
	}
	return Thumbnail{Data: data, Ext: ext}, nil
}

func validateImageBytes(data []byte) (string, bool) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxThumbDimension || cfg.Height > maxThumbDimension {
		return "", false
	}
	switch format {
	case "jpeg":
		return ".jpg", true
	case "png":
		return ".png", true
	default:
		return "", false
	}
}
