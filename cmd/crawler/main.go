package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Altafhossain72/go-catalog-crawler/internal/adidas"
	"github.com/Altafhossain72/go-catalog-crawler/internal/config"
	"github.com/Altafhossain72/go-catalog-crawler/internal/domain"
	"github.com/Altafhossain72/go-catalog-crawler/internal/export"
	"github.com/Altafhossain72/go-catalog-crawler/internal/pipeline"
	"github.com/Altafhossain72/go-catalog-crawler/internal/store"
	"github.com/Altafhossain72/go-catalog-crawler/internal/transport"
)

func main() {
	os.Exit(run())
}

// run isolates resource lifecycle so every defer executes cleanly before os.Exit.
func run() int {
	cfg := config.DefaultConfig()
	flag.StringVar(&cfg.Mode, "mode", cfg.Mode, "crawl mode: replay | http")
	flag.StringVar(&cfg.InputJSONL, "input", "", "raw captured JSONL path (required for replay mode)")
	flag.StringVar(&cfg.OutputXLSX, "output", cfg.OutputXLSX, "output Excel workbook path (.xlsx)")
	flag.StringVar(&cfg.StateWAL, "wal", cfg.StateWAL, "checkpoint/WAL file path")
	flag.StringVar(&cfg.DLQPath, "dlq", cfg.DLQPath, "dead-letter queue JSONL path")
	flag.IntVar(&cfg.TargetMin, "min", cfg.TargetMin, "minimum products required")
	flag.IntVar(&cfg.TargetMax, "max", cfg.TargetMax, "maximum products to collect")
	flag.IntVar(&cfg.Workers, "workers", cfg.Workers, "bounded worker pool concurrency")
	flag.IntVar(&cfg.MaxInFlight, "max-inflight", cfg.MaxInFlight, "bulkhead semaphore limit")
	flag.Float64Var(&cfg.RatePerSecond, "rate", cfg.RatePerSecond, "token-bucket requests per second")
	flag.DurationVar(&cfg.RequestTimeout, "timeout", cfg.RequestTimeout, "per-request timeout")
	flag.DurationVar(&cfg.LeaseTTL, "lease-ttl", cfg.LeaseTTL, "worker lease TTL (must exceed timeout+5s)")
	flag.StringVar(&cfg.BaseURL, "base-url", cfg.BaseURL, "canonical storefront base URL")
	flag.StringVar(&cfg.MetricsAddr, "metrics-addr", "", "optional addr for /healthz and /metrics (e.g. 127.0.0.1:9090)")
	flag.BoolVar(&cfg.AllowSmallCatalog, "allow-small", false, "allow fewer than 200 products (for tests/smoke runs)")
	flag.BoolVar(&cfg.AllowPartial, "allow-partial", false, "allow exit 0 when non-fatal partial error occurs above TargetMin")
	var embedImages bool
	flag.BoolVar(&embedImages, "embed-images", false, "fetch and embed in-memory thumbnails into Products!AA (auto-skipped above 500 products; zero VM disk cache)")
	flag.Parse()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	if err := cfg.Validate(); err != nil {
		logger.Error("invalid startup configuration", "err", err)
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(cfg.StateWAL, cfg.DLQPath)
	if err != nil {
		logger.Error("failed to open WAL store", "err", err)
		return 1
	}
	defer func() {
		if cErr := st.Close(); cErr != nil {
			logger.Error("failed to close WAL store", "err", cErr)
		}
	}()

	metrics := pipeline.NewMetrics()

	if cfg.MetricsAddr != "" {
		ln, lErr := net.Listen("tcp", cfg.MetricsAddr)
		if lErr != nil {
			logger.Error("failed to bind metrics server", "addr", cfg.MetricsAddr, "err", lErr)
			return 1
		}
		metricsSrv := &http.Server{
			Handler:           metrics.Handler(),
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       10 * time.Second,
			WriteTimeout:      10 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
		go func() {
			logger.Info("metrics server started", "addr", ln.Addr().String())
			if sErr := metricsSrv.Serve(ln); sErr != nil && !errors.Is(sErr, http.ErrServerClosed) {
				logger.Warn("metrics server error", "err", sErr)
			}
		}()
		defer func() {
			shCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if sErr := metricsSrv.Shutdown(shCtx); sErr != nil {
				logger.Warn("metrics server shutdown error", "err", sErr)
			}
		}()
	}

	var client transport.Client
	if cfg.Mode == "http" {
		client = transport.NewHTTPClient(
			cfg.RequestTimeout,
			cfg.MaxResponseBytes,
			cfg.UserAgent,
			cfg.MaxInFlight*2,
			transport.WithAllowedOrigin(cfg.BaseURL),
		)
		defer func() { _ = client.Close() }()
	}

	adapter := adidas.NewAdapter()
	crawler := pipeline.New(cfg, client, st, metrics, logger, adapter)

	var products []domain.ProductRecord
	if cfg.Mode == "replay" {
		products, err = crawler.RunReplay(ctx, cfg.InputJSONL)
	} else {
		products, err = crawler.RunHTTP(ctx)
	}

	if err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("crawl finished with error", "err", err, "collected", len(products))
		if !cfg.AllowPartial || len(products) == 0 {
			return 1
		}
	}

	if !cfg.AllowSmallCatalog && len(products) < cfg.TargetMin {
		logger.Error("collected product count below minimum requirement",
			"collected", len(products), "required_min", cfg.TargetMin)
		return 1
	}

	var thumbs map[string]export.Thumbnail
	if embedImages {
		var imgFailed int
		var skippedByCap bool
		thumbs, imgFailed, skippedByCap = export.FetchProductThumbnails(ctx, products, 6, adapter.AllowedImageHosts())
		if skippedByCap {
			logger.Warn("skipping embedded thumbnails: product count exceeds production cap",
				"products", len(products), "cap", export.MaxEmbedThumbnails)
		} else if ctx.Err() != nil {
			logger.Warn("thumbnail fetch interrupted by shutdown; exporting URL-only")
			thumbs = nil
		} else {
			logger.Info("thumbnails fetched in memory", "embedded", len(thumbs), "failed", imgFailed, "total", len(products))
		}
	}

	snap := metrics.Snapshot()
	if err := export.WriteWorkbook(products, export.Options{
		OutputPath: cfg.OutputXLSX,
		Mode:       cfg.Mode,
		BaseURL:    cfg.BaseURL,
		Metrics:    snap,
		Jobs:       st.Snapshot(),
		Thumbnails: thumbs,
	}); err != nil {
		logger.Error("failed to export Excel workbook", "err", err)
		return 1
	}

	logger.Info("export complete",
		"output", cfg.OutputXLSX,
		"products", len(products),
		"metrics", snap,
	)
	return 0
}
