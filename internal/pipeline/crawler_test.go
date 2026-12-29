package pipeline_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Altafhossain72/go-catalog-crawler/internal/adidas"
	"github.com/Altafhossain72/go-catalog-crawler/internal/config"
	"github.com/Altafhossain72/go-catalog-crawler/internal/domain"
	"github.com/Altafhossain72/go-catalog-crawler/internal/export"
	"github.com/Altafhossain72/go-catalog-crawler/internal/pipeline"
	"github.com/Altafhossain72/go-catalog-crawler/internal/store"
	"github.com/Altafhossain72/go-catalog-crawler/internal/transport"
	"github.com/xuri/excelize/v2"
)

func TestCrawlerChaosEndToEndAndExcelExport(t *testing.T) {
	var p1DetailHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/search/tf/taxonomy":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"breadcrumbs":[{"text":"メンズ"},{"text":"ウェア・服"}],
				"itemList":{"count":2,"viewSize":48,"startIndex":0,"items":[
					{"productId":"PROD01","modelId":"MOD1","displayName":"Jacket One","link":"/j1/PROD01.html","division":"clothing","price":10000,"salePrice":10000,"ratingCount":-99},
					{"productId":"PROD02","modelId":"MOD2","displayName":"=SUM(1+1) Evil Formula","link":"/j2/PROD02.html","division":"shoes","price":12000,"salePrice":9600,"ratingCount":5}
				]}
			}`))
		case "/gw/prd/details/PROD01/detail":
			// Chaos: first call returns 503 transient failure, second succeeds!
			if p1DetailHits.Add(1) == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"product_id":"PROD01","product_name":"Jacket One","model_number":"MOD1","division":"clothing","size_category":"tops","original_price":10000,"display_currency":"JPY"}`))
		case "/gw/prd/details/PROD02/detail":
			// Chaos: simulates 200 OK HTML WAF interstitial -> must fail-closed to MANUAL_REVIEW!
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<!DOCTYPE html><html><body>Access Denied</body></html>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	cfg := config.DefaultConfig()
	cfg.Mode = "http"
	cfg.BaseURL = srv.URL
	cfg.AllowSmallCatalog = true
	cfg.TargetMin = 1
	cfg.TargetMax = 10
	cfg.Workers = 2
	cfg.MaxInFlight = 2
	cfg.RatePerSecond = 100
	cfg.RateBurst = 10
	cfg.RequestTimeout = 2 * time.Second
	cfg.LeaseTTL = 10 * time.Second
	cfg.RetryBaseDelay = 5 * time.Millisecond
	cfg.RetryMaxDelay = 20 * time.Millisecond
	cfg.WAFCooldown = 10 * time.Millisecond
	cfg.StateWAL = filepath.Join(dir, "wal.jsonl")
	cfg.DLQPath = filepath.Join(dir, "dlq.jsonl")
	cfg.OutputXLSX = filepath.Join(dir, "out.xlsx")

	if err := cfg.Validate(); err != nil {
		t.Fatalf("config validate failed: %v", err)
	}
	st, err := store.Open(cfg.StateWAL, cfg.DLQPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cli := transport.NewHTTPClient(cfg.RequestTimeout, cfg.MaxResponseBytes, "test-agent", 4, transport.WithAllowedOrigin(cfg.BaseURL))
	defer cli.Close()

	metrics := pipeline.NewMetrics()
	c := pipeline.New(cfg, cli, st, metrics, nil, adidas.NewAdapter())
	products, err := c.RunHTTP(context.Background())
	if err != nil {
		t.Fatalf("RunHTTP unexpected err: %v", err)
	}
	if len(products) != 1 || products[0].ProductID != "PROD01" {
		t.Fatalf("expected PROD01 recovered after 503 retry, got %+v", products)
	}
	if products[0].ProductURL == "" {
		t.Fatalf("expected PROD01 ProductURL preserved from TaxonomySeed.RawJSON in live HTTP mode")
	}
	if metrics.WAFBlocked.Load() != 1 || metrics.ManualReview.Load() != 1 {
		t.Fatalf("expected PROD02 HTML WAF page classified as WAF_BLOCKED->MANUAL_REVIEW, got waf=%d manual=%d",
			metrics.WAFBlocked.Load(), metrics.ManualReview.Load())
	}

	if err := export.WriteWorkbook(products, export.Options{
		OutputPath: cfg.OutputXLSX, Mode: "http", BaseURL: cfg.BaseURL,
		Metrics: metrics.Snapshot(), Jobs: st.Snapshot(),
	}); err != nil {
		t.Fatalf("WriteWorkbook failed: %v", err)
	}
	f, err := excelize.OpenFile(cfg.OutputXLSX)
	if err != nil {
		t.Fatalf("reopen xlsx failed: %v", err)
	}
	defer f.Close()
	if len(f.GetSheetList()) != 8 {
		t.Fatalf("expected 8 sheets, got %v", f.GetSheetList())
	}
}

func TestRunReplayFixtureEndToEnd(t *testing.T) {
	dir := t.TempDir()
	cfg := config.DefaultConfig()
	cfg.Mode = "replay"
	cfg.InputJSONL = filepath.Join("..", "..", "testdata", "fixtures", "sample_2_products.jsonl")
	cfg.OutputXLSX = filepath.Join(dir, "replay.xlsx")
	cfg.StateWAL = filepath.Join(dir, "replay.wal.jsonl")
	cfg.DLQPath = filepath.Join(dir, "replay_dlq.jsonl")
	cfg.AllowSmallCatalog = true
	cfg.TargetMin = 1
	cfg.TargetMax = 2

	if err := cfg.Validate(); err != nil {
		t.Fatalf("config validate failed: %v", err)
	}
	st, err := store.Open(cfg.StateWAL, cfg.DLQPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	metrics := pipeline.NewMetrics()
	c := pipeline.New(cfg, nil, st, metrics, nil, adidas.NewAdapter())
	products, err := c.RunReplay(context.Background(), cfg.InputJSONL)
	if err != nil {
		t.Fatalf("RunReplay failed: %v", err)
	}
	if len(products) != 2 {
		t.Fatalf("expected 2 products from fixture, got %d", len(products))
	}
	for _, p := range products {
		job, ok := st.Get(p.ProductID)
		if !ok || job.Status != domain.StatusCompleted {
			t.Fatalf("expected WAL COMPLETED for %s, got ok=%v status=%s", p.ProductID, ok, job.Status)
		}
	}

	if err := export.WriteWorkbook(products, export.Options{
		OutputPath: cfg.OutputXLSX, Mode: "replay", BaseURL: cfg.BaseURL,
		Metrics: metrics.Snapshot(), Jobs: st.Snapshot(),
	}); err != nil {
		t.Fatalf("WriteWorkbook failed: %v", err)
	}
	f, err := excelize.OpenFile(cfg.OutputXLSX)
	if err != nil {
		t.Fatalf("reopen replay xlsx failed: %v", err)
	}
	defer f.Close()
	if len(f.GetSheetList()) != 8 {
		t.Fatalf("expected 8 sheets, got %v", f.GetSheetList())
	}
}

func TestReviewsENFallbackAndBulkheadBelowWorkers(t *testing.T) {
	var enHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/search/tf/taxonomy":
			_, _ = w.Write([]byte(`{
				"breadcrumbs":[{"text":"メンズ"}],
				"itemList":{"count":1,"viewSize":48,"startIndex":0,"items":[
					{"productId":"PROD01","modelId":"MOD1","displayName":"Fallback Test","link":"/j1/PROD01.html","division":"clothing","price":5000,"salePrice":5000}
				]}
			}`))
		case "/gw/prd/details/PROD01/detail":
			_, _ = w.Write([]byte(`{"product_id":"PROD01","product_name":"Fallback Test","model_number":"MOD1","division":"clothing","size_category":"tops","original_price":5000,"display_currency":"JPY"}`))
		case "/gw/prd/reviews/PROD01/statistics/MOD1":
			_, _ = w.Write([]byte(`{"total_review_count":1,"average_overall_rating":5.0}`))
		case "/api/models/MOD1/reviews":
			if r.URL.Query().Get("bazaarVoiceLocale") == "en_US" {
				enHits.Add(1)
				_, _ = w.Write([]byte(`{"totalResults":1,"reviews":[{"id":"rev-en-1","rating":5,"title":"Great","text":"Fits well","submissionTime":"2026-01-01T00:00:00Z"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"totalResults":0,"reviews":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	cfg := config.DefaultConfig()
	cfg.Mode = "http"
	cfg.BaseURL = srv.URL
	cfg.AllowSmallCatalog = true
	cfg.TargetMin = 1
	cfg.TargetMax = 5
	cfg.Workers = 4
	cfg.MaxInFlight = 2 // verifies bulkhead < workers is now permitted
	cfg.RatePerSecond = 100
	cfg.RateBurst = 10
	cfg.RequestTimeout = 2 * time.Second
	cfg.LeaseTTL = 10 * time.Second
	cfg.StateWAL = filepath.Join(dir, "wal.jsonl")
	cfg.DLQPath = filepath.Join(dir, "dlq.jsonl")

	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected MaxInFlight < Workers to validate, got: %v", err)
	}
	st, err := store.Open(cfg.StateWAL, cfg.DLQPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cli := transport.NewHTTPClient(cfg.RequestTimeout, cfg.MaxResponseBytes, "test-agent", 4, transport.WithAllowedOrigin(cfg.BaseURL))
	defer cli.Close()

	c := pipeline.New(cfg, cli, st, pipeline.NewMetrics(), nil, adidas.NewAdapter())
	products, err := c.RunHTTP(context.Background())
	if err != nil {
		t.Fatalf("RunHTTP failed: %v", err)
	}
	if len(products) != 1 || len(products[0].Reviews) != 1 || products[0].Reviews[0].ReviewID != "rev-en-1" {
		t.Fatalf("expected en_US review fallback populated, got %+v", products)
	}
	if enHits.Load() != 1 {
		t.Fatalf("expected 1 en_US fallback call, got %d", enHits.Load())
	}
}
