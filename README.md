# go-catalog-crawler

Production-grade **Go** e-commerce catalog crawler framework & normalized Excel exporter, demonstrated here on the **`www.adidas.jp/men`** storefront catalog.

- **100% Go** (Go 1.26, single direct dependency: `github.com/xuri/excelize/v2` — zero CGO).
- **237 real human men's/unisex products** from `www.adidas.jp/men` (within the 200–300 requirement): **207 clothing** and **30 footwear** (**123 Men's `M`**, **114 Unisex `U`**). The 13 pet-wear accessories (`ペットウエア`) surfaced by adidas.jp's `/men/` taxonomy endpoint are automatically filtered out (`adidas.IsPetWear`).
- **Committed deliverable:** [`output/adidas_jp_men_products.xlsx`](output/adidas_jp_men_products.xlsx) (`0644`, ~1.9 MB, **8 sheets**, **237 single-cell sort/filter-safe embedded thumbnails**, **2,114 clickable 1NF gallery images**, **2,403 live Excel formulas with 100% cached `<v>` values**, **6,592 external + 7 internal native OOXML hyperlinks**, `fullCalcOnLoad="true"`, **0 formula errors**).

---

## Quick Start (How to Run)

### Prerequisites
- **Go 1.26+** (`go version`)
- `make` (optional; raw `go` commands work directly too)
- No CGO, no database, no Docker required.

### 1. Run tests & build
```bash
# Run unit, concurrency (-race), chaos-injection, WAL recovery, replay, and Excel XML tests
make race

# Format & static analysis
make fmt && make vet

# Build binary -> bin/crawler
make build
```

### 2. Fresh-clone smoke test (works out of the box)
Uses the committed 2-product fixture (`testdata/fixtures/sample_2_products.jsonl`) and writes temporary artifacts into gitignored `bin/`:
```bash
make smoke
# Output: bin/smoke_test.xlsx (plus bin/smoke.wal.jsonl & bin/smoke_dlq.jsonl)
```

### 3. Full 237-product deterministic replay
Replays the 250 raw captured API bundles through the exact same deduplication, `adidas.IsPetWear` filter (excludes 13 pet-wear accessories), WAL state-machine, validation, metrics, and Excel export pipeline:
```bash
# Uses output/adidas_jp_men_250.jsonl -> output/adidas_jp_men_products.xlsx (with -embed-images)
make run-replay

# Or pass custom paths directly (add -embed-images to embed single-cell thumbnails):
./bin/crawler \
  -mode replay \
  -input /path/to/raw_bundles.jsonl \
  -output output/adidas_jp_men_products.xlsx \
  -wal output/crawl_state.wal.jsonl \
  -dlq output/dead_letters.jsonl \
  -embed-images
```
> **Note:** The 9 MB raw capture `output/adidas_jp_men_250.jsonl` is gitignored. The generated workbook `output/adidas_jp_men_products.xlsx` is already committed in the repository, and `testdata/fixtures/sample_2_products.jsonl` is committed for immediate local execution via `make smoke`.

### 4. Live HTTP mode + optional metrics server
```bash
./bin/crawler \
  -mode http \
  -min 200 \
  -max 250 \
  -workers 3 \
  -max-inflight 4 \
  -rate 1.5 \
  -metrics-addr 127.0.0.1:9090
```
While running with `-metrics-addr`, probe the local observability server:
```bash
curl http://127.0.0.1:9090/healthz
curl http://127.0.0.1:9090/metrics
```
> **Bot-protection note:** Raw non-browser HTTP requests to `www.adidas.jp` receive an Akamai Bot Manager `403` interstitial. This repo deliberately contains **zero** TLS-fingerprint spoofing, cookie theft, or anti-bot bypass code. The crawler classifies `403`/HTML WAF pages as `BLOCKED_WAF`, stops blind retries, penalizes the limiter, and routes jobs to `PENDING_MANUAL_REVIEW` + DLQ.

### CLI Flags Reference

| Flag | Default | Description |
|---|---|---|
| `-mode` | `replay` | Pipeline mode: `replay` or `http` |
| `-input` | `""` | Path to raw captured JSONL (required in `replay` mode) |
| `-output` | `output/adidas_jp_men_products.xlsx` | Output Excel workbook path (`.xlsx`) |
| `-wal` | `output/crawl_state.wal.jsonl` | Append-only fsync WAL state file (`0600`, `flock`) |
| `-dlq` | `output/dead_letters.jsonl` | Dead-letter queue JSONL for permanent/manual-review failures |
| `-min` | `200` | Minimum products required (assignment enforces `200..300` unless `-allow-small`) |
| `-max` | `300` | Maximum products to collect |
| `-workers` | `3` | Bounded worker pool concurrency (`1..64`) |
| `-max-inflight` | `4` | Bulkhead semaphore cap (`1..256`; may be set `< workers`) |
| `-rate` | `1.5` | Token-bucket requests per second |
| `-timeout` | `15s` | Per-request timeout |
| `-lease-ttl` | `60s` | Worker lease TTL (startup enforces `LeaseTTL >= RequestTimeout + 5s`) |
| `-base-url` | `https://www.adidas.jp` | Canonical storefront base URL |
| `-metrics-addr` | `""` | Optional listen address for `/healthz` and `/metrics` |
| `-embed-images` | `false` | Fetch & embed deduplicated `160×160` thumbnails in memory into `Products!AA` over HTTP/2 (`128 KiB`/img, `16 MiB` total cap, auto-skipped when `> 500` products; `AA` hidden when disabled) |
| `-allow-small` | `false` | Allow fewer than 200 products (tests / `make smoke`) |
| `-allow-partial` | `false` | Exit `0` on non-fatal partial error when at least 1 product succeeded (still enforces `-min` unless `-allow-small` is set) |

### Output Files & Permissions
- `*.xlsx` (`0644`): Written atomically via temp `.xlsx` → `fsync` → `rename` → dir `fsync`.
- `*.wal.jsonl` (`0600`): Exclusive non-blocking `flock`; crash-safe truncated-tail recovery; fails closed on mid-file corruption.
- `dead_letters.jsonl` (`0600`): One JSON line per `FAILED_PERMANENT` or `PENDING_MANUAL_REVIEW` job.

---

## Excel Workbook (`.xlsx`) Pattern & Structure

`output/adidas_jp_men_products.xlsx` is organized in **1NF normalized relational sheets** matching the exact reading order of the **catalog specification (p.1–6)** instead of cramming nested arrays into unreadable JSON blobs inside one sheet.

### Relational Sheet Map

```text
  [Summary]      Executive KPI dashboard (13 KPIs / 36 cached formulas + 7 native internal tab links)
  [FieldGuide]   Specification p.1–6 -> API -> Sheet/Column map + live fill-rate coverage

  [Products] (237 rows × 56 cols, sorted: clothing -> shoes; single-cell embedded thumbnails in AA)
      ├── 1 : N ──▶ [SizeChart]            (3,490 rows × 19 cols — 12/12 Japanese keys normalized)
      ├── 1 : N ──▶ [ProductImages]        (2,114 rows × 7 cols — every unique image clickable)
      ├── 1 : N ──▶ [CoordinatedProducts]  (945 rows × 14 cols — Complete The Look only)
      ├── 1 : N ──▶ [Reviews]              (970 rows × 19 cols — 732 unique Review IDs, bool Recommended)
      └── 1 : 1 ──▶ [CrawlAudit]           (237 rows × 8 cols — WAL state-machine audit log)
```

### Consistent Layout Pattern (Every Data Sheet)

Every one of the 6 data sheets follows the same predictable, analyst- and DB-friendly pattern:
1. **Row 1 — Colored section bands:** Merged visual group headers showing which specification page/domain each column block belongs to (e.g., `1. Identity & Category (Spec p.1–2)`, `2. Color, Pricing & Stock (Spec p.2)`).
2. **Row 2 — Structured Excel Table headers with AutoFilter dropdowns:** Every sheet is registered as a real OOXML Table (`tbl*`) with filter/sort controls directly on Row 2. *(When importing into `pandas` / `DuckDB` / `Polars`, pass `header=1` / `skiprows=1`.)*
3. **Rows 3..N — Normalized data rows:**
   - **Frozen panes:** `Products` freezes rows 1–2 **and** column A (`Product ID`); the other 5 data sheets freeze rows 1–2.
   - **Native OOXML `<hyperlink>` elements (6,592 external + 7 internal nav):** Attached post-`Flush()` (`Products`: 474, `ProductImages`: 4,228, `CoordinatedProducts`: 1,890, plus 7 internal `Location` links on `Summary`) instead of `=HYPERLINK()` formulas, avoiding Excel's 255-character formula limit and keeping links clickable in Protected View.
   - **Live formulas with cached `<v>` values (2,403 total, 100% cached, 0 errors):** `fullCalcOnLoad="true"`, live `Sale %` / `Discount %`, and live cross-sheet `COUNTIF`/`COUNTIFS` counts linking `Products` to `SizeChart`, `ProductImages`, `CoordinatedProducts`, and `Reviews` — plus precomputed numeric `<v>` elements so headless readers (`pandas`, `DuckDB`, `openpyxl data_only=True`) never read `NULL`.
   - **DB-ready types:** Empty numeric cells are true blanks (`nil`, zero empty-string type poisoning) and `Reviews!J` (`Recommended`) uses native Excel booleans (`TRUE`/`FALSE`/blank).
   - **OWASP formula-injection safety:** Untrusted text starting with `=`, `+`, `-`, `@`, `|`, `\t`, `\r`, or `\n` is neutralized before writing.
   - **Print & readability:** Landscape fit-to-1-page-wide setup, CJK-aware dynamic row heights on `Reviews` (up to 409 pt), semantic status badges, colored sheet tabs.

### Sheet-by-Sheet Reading Guide

| Sheet | Data Rows × Cols | Row-1 Section Bands | Purpose & Key Pattern |
|---|---:|---|---|
| `Summary` | — × 6 | Title banner | 13 formula-driven KPIs (36 cached formulas + 7 native internal tab nav links), Division/Category/Gender (`M`/`U`) breakdowns, pipeline telemetry, DB-readiness note. Fits 1 landscape page. |
| `FieldGuide` | 20 × 6 | Title banner | Traceability matrix from specification p.1–6 → API endpoint → Sheet/Column, with live fill-rate % and Next.js migration notes. Fits 1 landscape page. |
| `Products` | 237 × 55 | 9 bands (`1. Identity & Category` … `9. Crawl Audit`) | **Parent table (1 row per product).** Key columns: `Product ID`, `Model Number`, `Product Detail URL`, pricing (`Original`/`Sale`/`Ex-VAT`/`Sale %`), stock/sizes, `Size Summary`, `Primary Image URL` + **`Image Preview` (`AA`, visual-only single-cell `160×160` clickable embedded thumbnail; hidden when `-embed-images=false`)**, live `Image Count` *(full gallery lives in 1NF `ProductImages`)*, descriptions, newline-separated `Special Functions`, `Keywords (comma-separated)`, live cross-sheet counts (`Size Chart Rows`, `Garment Rows`, `CTL Count`, `Review Rows`), review summary, and `Missing Sections`. |
| `SizeChart` | 3,490 × 19 | 4 bands (`1. Product & Chart Source`, `2. Size Order`, `3. Normalized Measurements — All 12/12 Keys (cm)`, `4. Full Ordered Line`) | **Most critical table per spec p.3.** One row per `(Product, Source Type, Size)` in exact storefront sequence (`Sequence #1..N`). Actual per-product **`garment-measurement` (1,834 rows)** comes before generic **`size-guide` (1,656 rows)**. Splits `Sleeve (袖丈)` from `Raglan / Total Sleeve (ラグラン・総袖丈)`, includes `Cuff Width (袖口幅)` & `Hood Length (フード長さ)`, and preserves the full ordered line in col S. |
| `ProductImages` | 2,114 × 7 | 3 bands (`1. Parent Product`, `2. Order & Primary Flag`, `3. Clickable Image Links (OOXML)`) | **1NF gallery table (1 row per unique image).** Collapses duplicate `w_600`/`w_1200` transforms (41 dupes removed, preferring `w_1200`), marks `Is Primary` as a native boolean, and attaches native OOXML hyperlinks to **every** `Image URL` (`F`) and `Product Detail URL` (`G`). |
| `CoordinatedProducts` | 945 × 14 | 4 bands (`1. Parent Product`, `2. Coordinated Item`, `3. Pricing (JPY)`, `4. Links & Rec Type`) | Complete The Look (`rec_type="ctl"`) pairings linked by `Parent Product ID`, with live cached `Discount %` formula and clickable Image + Product URLs. |
| `Reviews` | 970 × 19 | 3 bands (`1. Product Link`, `2. Individual Review`, `3. Product-Level Sub-Rating Context (/5)`) | Latest 10 reviews/product (`ja_JP` + `en*` fallback; 732 unique `Review ID`s because colorways share `model_number`). Native boolean `Recommended` (`J`), `Reviewed Color`, and product-level average sub-ratings in cols N–S. |
| `CrawlAudit` | 237 × 8 | 3 bands (`1. Job Identity`, `2. WAL State Machine`, `3. Errors & Timestamp`) | Verifies durable WAL execution: `Status` (`COMPLETED`), `Version`, `Attempts`, `Last Error Class`, `Last Error`, `Updated At (UTC)`. |

For exact field-by-field mapping and storefront migration findings, see [`docs/DATA_DICTIONARY.md`](docs/DATA_DICTIONARY.md).

---

## API Documentation (Swagger / OpenAPI)

A complete OpenAPI 3.0.3 (Swagger) specification is provided at [`docs/openapi.yaml`](docs/openapi.yaml). It documents:

| Surface | Base URL | Endpoints |
|---|---|---|
| **Local Observability API** *(served by binary with `-metrics-addr`)* | `http://127.0.0.1:9090` | `GET /healthz`, `GET /metrics` (16 Prometheus metrics) |
| **Upstream Storefront APIs** *(external read-only APIs consumed by crawler)* | `https://www.adidas.jp` | `GET /api/search/tf/taxonomy`, `GET /gw/prd/details/{productId}/detail`, `GET /api/products/{productId}/availability`, `GET /size-chart/api/size-chart/{sizeChartId}`, `GET /gw/prd/recommendations/products/{productId}/ctl,ymal`, `GET /gw/prd/reviews/{productId}/statistics/{modelNumber}`, `GET /api/models/{modelNumber}/reviews` |

### Viewing the Swagger Spec
- **VS Code / IDE:** Install an OpenAPI extension (e.g. *Swagger Viewer* or *OpenAPI (Swagger) Editor*) and open `docs/openapi.yaml`.
- **Docker (Swagger UI):**
  ```bash
  docker run --rm -p 8080:8080 \
    -e SWAGGER_JSON=/spec/openapi.yaml \
    -v "$PWD/docs:/spec:ro" \
    swaggerapi/swagger-ui
  # Open http://localhost:8080
  ```
- **Browser:** Paste `docs/openapi.yaml` into [https://editor.swagger.io](https://editor.swagger.io).

---

## Architecture & Implementation at a Glance

```text
  cmd/crawler (Fail-fast Config.Validate · SIGINT/SIGTERM · /healthz /metrics)
          │
          ▼
  pipeline.Crawler (Discovery -> LRU BoundedSet Dedup -> Bounded Worker Pool)
          │
          │  Per-Request Defense Stack:
          │    BoundedRetry (equal jitter, Retry-After floor)
          │      -> RateLimiter (token bucket + capped jittered Penalize)
          │        -> Bulkhead (bounded semaphore, sync.Once release)
          │          -> CircuitBreaker (CLOSED / OPEN / HALF_OPEN, slow-call trip)
          │            -> transport.Client (HTTPS/SSRF guard, LimitReader, drain)
          │
          ├──▶ store.Store (fsync WAL · 0600 + flock · 16B CSPRNG lease fencing · DLQ)
          └──▶ export.WriteWorkbook (StreamWriter · 8 sheets · atomic rename · 0644)
```

### What Is Implemented

| Area | Implementation | Why It Matters |
|---|---|---|
| **Multi-Site Decoupling (`SiteAdapter`)** | `pipeline.Crawler` depends only on the `SiteAdapter` interface (structural typing); `internal/adidas/adapter.go` is wired solely in `cmd/crawler/main.go`, and `export/images.go` accepts `allowedHosts []string` | Adding a new site (e.g. Nike, Uniqlo) requires **zero changes** to resilience, transport, WAL store, or orchestration. |
| **Explicit State Machine** | `DISCOVERED → IN_FLIGHT → COMPLETED / FAILED_RETRYABLE / FAILED_PERMANENT / PENDING_MANUAL_REVIEW` (`CanReclaimExpiredLease` for expired leases) | Zero silent failures or ambiguous states; full auditability in `CrawlAudit`. |
| **Crash-Safe WAL & Fencing** | Append-only fsync JSONL WAL (`0600`, exclusive non-blocking `flock`), 16-byte CSPRNG `ClaimOwner` token + monotonic optimistic `Version` | Survives hard kills (truncates torn tail; fails closed on mid-file corruption) and blocks zombie workers. |
| **Resilience & Chaos Handling** | `BoundedRetry` (equal jitter), `RateLimiter` (global jittered `Penalize`), `Bulkhead` semaphore, `CircuitBreaker` (panic-safe, slow-call trip, half-open probe timeout) | Survives `429`, `5xx`, slow upstreams, and `403`/HTML WAF blocks without retry storms or blind-retry bans. |
| **Security Hardening** | HTTPS + same-origin redirect check (no downgrade, scrubs `Authorization`/`Cookie`), non-loopback private-IP SSRF dial guard, `io.LimitReader` cap, TLS 1.2+, regex ID/path sanitization, OWASP formula-injection escaping | Safe against SSRF, oversized payloads, path traversal, and malicious spreadsheet formula execution. |
| **Memory & Resource Hygiene** | `O(maxSize)` LRU `BoundedSet`, streaming JSONL & `excelize.StreamWriter`, HTTP body drain + close, `defer timer.Stop()`, `sync.WaitGroup` shutdown, non-STW `runtime/metrics` | Predictable memory ceiling, zero leaked goroutines/sockets/timers across long runs. |
| **Data Quality & Normalization** | `adidas.IsPetWear` excludes 13 dog-wear accessories surfaced by `/men/`; `ratingCount: -99` → `0`; `PREVIEW` excluded from stock; `12/12` Japanese garment keys normalized (`袖丈` vs `ラグラン・総袖丈`, `袖口幅`, `フード長さ`); `ja_JP` → `en_US` review fallback | Clean, analyst-ready men's catalog aligned to every field in the specification. |
| **Excel Engineering** | **8** normalized sheets, Row-1 colored section bands, Row-2 Excel Tables (`tbl*`) + AutoFilters, frozen panes, **6,592** external + **7** internal native OOXML `<hyperlink>` tags (incl. all 2,114 unique gallery images in `ProductImages`), **2,403** live formulas (100% cached numeric `<v>`, `fullCalcOnLoad="true"`, **0 errors**), native booleans, true blank numeric cells | Opens cleanly in Excel 2016–365, LibreOffice Calc, Google Sheets, `pandas`, `DuckDB`, and `openpyxl`. |
| **Image Strategy (Deliverable vs. Scale)** | **Deliverable:** opt-in `-embed-images` fetches deduplicated `160×160` JPEGs purely **in memory** over HTTP/2 (`128 KiB`/img, `16 MiB` total cap, `2048px` dim guard, `defer CloseIdleConnections()`, `MaxEmbedThumbnails=500`, single-cell sort/filter-safe `twoCellAnchor`). **Production at scale:** default `-embed-images=false` (URL-only, `AA` hidden) — use `<img loading="lazy">` in web/BI UIs or `S3/GCS/MinIO` + SHA-256 dedup + lifecycle expiration (or `=IFERROR(_xlfn.IMAGE(url), "Open URL")` for live M365 sheets). | Offline-safe visual polish for small review workbooks with zero VM disk bloat or memory pressure at millions-of-runs scale. |
| **Observability & Ops** | Fail-fast `Config.Validate()` (`LeaseTTL >= RequestTimeout + 5s`, NaN/Inf/URL checks), structured JSON `slog` logs, `/healthz`, Prometheus `/metrics` (16 metrics), graceful `SIGINT`/`SIGTERM` shutdown | Ready for container orchestration and alerting without changing core logic. |
| **Testing & Verification** | `go vet`, `go test -race -cover` across all packages: unit, concurrency, chaos-injection (`503` retry, `200 OK` HTML WAF), SSRF/redirect blocking, WAL torn-tail & mid-file corruption, `RunReplay` fixture E2E, `en_US` fallback, single-cell XML anchor check, `WrapText` regression, `IsPetWear` filter, and `make smoke` | Verified end-to-end with zero race conditions and zero formula/overflow defects. |

> **Scaling path (237 items → millions):** Swap the local WAL for PostgreSQL (`FOR UPDATE SKIP LOCKED` lease claiming), partition discovery across stateless workers via Kafka/RabbitMQ, move `BoundedSet` and `RateLimiter` to Redis, and serve thumbnails via CDN / object storage.

## Documentation & Project Structure

- [`docs/openapi.yaml`](docs/openapi.yaml) — OpenAPI 3.0 (Swagger) documentation for observability and upstream APIs.
- [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) — system design, chaos handling, high-traffic scaling, memory hygiene, DSA choices, and bot-protection note.
- [`docs/DATA_DICTIONARY.md`](docs/DATA_DICTIONARY.md) — field-by-field mapping from the catalog specification to the live API and Excel sheets.

```text
cmd/crawler/          CLI entry point, fail-fast validation, signal handling, metrics server
internal/config/      Configuration & startup safety invariants
internal/domain/      Product models, error taxonomy, explicit state machine
internal/resilience/  RateLimiter, CircuitBreaker, Bulkhead, Retry, BoundedSet LRU
internal/transport/   Swappable Client interface, hardened HTTP client, JSONL streamer
internal/adidas/      adidas.jp SiteAdapter implementation (URLs, parsers, pet-wear filter, keyword synthesizer)
internal/store/       Crash-safe fsync WAL store with owner-token fencing & DLQ
internal/pipeline/    Site-agnostic Crawler orchestration, SiteAdapter interface & Prometheus metrics
internal/export/      Streaming 8-sheet Excel exporter, OOXML formula cache injector, HTTP/2 in-memory thumbnails, formula safety
testdata/fixtures/    Committed 2-product JSONL fixture for `make smoke`
docs/                 OpenAPI/Swagger spec, architecture, and data dictionary
output/               Committed 237-product workbook (`adidas_jp_men_products.xlsx`)
```
