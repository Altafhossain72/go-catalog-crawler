# Architecture & Production Engineering Design

This Go crawler is engineered with production-grade reliability discipline: explicit state machines, fail-closed error taxonomy, owner-token fenced leases, bounded concurrency, transactional WAL durability, and zero silent failure.

## 1. High-Level Pipeline

```
  ┌──────────────────────────────────────────────────────────────────────┐
  │                       cmd/crawler (Composition Root)                 │
  │   Fail-fast Config.Validate()  ·  SIGINT/SIGTERM  ·  /healthz /metrics│
  └──────────────────────────────────┬───────────────────────────────────┘
                                     ▼
  ┌──────────────────────────────────────────────────────────────────────┐
  │                         pipeline.Crawler                             │
  │  Discovery -> BoundedSet Dedup -> WAL Register -> Bounded Worker Pool│
  │                                                                      │
  │  Per-Request Defense Stack:                                          │
  │    Bounded Retry (exponential backoff + equal jitter)                │
  │      -> RateLimiter (token bucket + capped jittered Penalize)        │
  │        -> Bulkhead (bounded semaphore)                               │
  │          -> CircuitBreaker.Allow() (Closed / Open / HalfOpen)        │
  │            -> transport.Client (HTTPS/SSRF guard, LimitReader, drain)│
  └──────────────────────────────────┬───────────────────────────────────┘
                                     ▼
  ┌─────────────────────────┐                ┌──────────────────────────┐
  │   store.Store (WAL)     │                │   export.WriteWorkbook   │
  │ • Append-only fsync WAL │                │ • excelize StreamWriter  │
  │ • 0600 + flock lock     │                │ • 8 styled sheets (0644) │
  │ • Optimistic version    │                │ • 36 Summary / 2,403 tot.│
  │ • 16B CSPRNG lease token│                │   cached live formulas   │
  │ • Explicit state machine│                │ • Freeze panes + Tables  │
  │ • Dead-letter JSONL     │                │ • Formula-injection safe │
  │                         │                │ • Atomic tmp -> rename   │
  └─────────────────────────┘                └──────────────────────────┘
```

## 2. Explicit State Machine & Lease Fencing

Every product crawl job passes through validated transitions only (`internal/domain/state.go`):

```
DISCOVERED -> IN_FLIGHT -> COMPLETED
                  │
                  ├── (transient / retryable) -> FAILED_RETRYABLE -> IN_FLIGHT (bounded)
                  ├── (404 / parse error)     -> FAILED_PERMANENT -> DLQ
                  └── (403 WAF / exhausted)   -> PENDING_MANUAL_REVIEW -> DLQ
```

- **Fencing against zombie workers**: `Claim` issues a 16-byte CSPRNG `ClaimOwner` token and increments `Version`. `Transition` rejects empty owner tokens, rejects `to == IN_FLIGHT` (expired-lease reclaim is gated explicitly via `domain.CanReclaimExpiredLease` inside `Claim`), and rejects writes if either `ClaimOwner` or `Version` does not match.
- **Startup safety invariant**: `config.Config.Validate()` refuses startup unless `LeaseTTL >= RequestTimeout + 5s`, and validates base URL scheme/host/credentials, NaN/Inf floats, distinct WAL/DLQ paths, and pagination bounds.
- **Crash-safe WAL replay**: `store.Open` acquires an exclusive non-blocking `flock` (mode `0700`/`0600`), replays prior WAL events idempotently (truncating and syncing only a corrupt trailing line from a hard kill; failing closed on mid-file corruption), and truncates partial writes before incrementing `seq` after `Sync()`.
- **Note on scope & trade-offs**: An append-only fsync WAL with lease fencing keeps state auditing explicit and crash-safe without pulling in a database. Intentional scope limits for this take-home binary: `RunHTTP` does not yet persist completed product payloads to disk for cross-restart Excel export, and `FAILED_RETRYABLE` jobs are recorded for the next run rather than re-queued in-process. `RunHTTP` fetches `en*` review fallback when `ja_JP` returns 0 reviews and `review_stats` reports `total_review_count > 0`.

## 3. Exception Handling & Chaos Scenarios

| Chaos Scenario | Classification | System Reaction |
|---|---|---|
| HTTP `500/502/503/504` | `RETRYABLE` | Exponential backoff + equal jitter; `503` `Retry-After` (clamped ≤ 300s) triggers limiter cooldown; counts toward circuit breaker |
| HTTP `429 Too Many Requests` | `RATE_LIMITED` | Honors `Retry-After`; calls `RateLimiter.Penalize` (`lastRefill = cooldownUntil` + cap + up to 20% jitter) to prevent post-cooldown bursts |
| HTTP `403` or `200 OK` HTML WAF interstitial | `BLOCKED_WAF` | **No blind retry** (avoids escalating bans); trips breaker tracking; penalizes limiter; routes job to `PENDING_MANUAL_REVIEW` + DLQ |
| Slow upstream (> `CBSlowCall`) returning HTTP `200` | Slow call | Counted toward circuit breaker slow-call ratio to stop thread/connection pile-up |
| HTTP `404` / `410` | `NOT_FOUND` | Terminal `FAILED_PERMANENT` immediately |
| Cross-origin redirect / HTTPS downgrade / private IP | Transport guard | Blocked by `CheckRedirect` (max 5 hops, scrubs `Authorization`/`Cookie`) and `net.Dialer.Control` SSRF check (skipped only for loopback test origins) |
| Oversized response / zip bomb | `RESPONSE_SIZE_EXCEEDED` | Hard `io.LimitReader(maxBytes+1)` cap prevents OOM |
| Missing optional sub-resource (e.g. `size-chart-NA` on shoes, empty reviews) | Partial success | Preserves core product record; explicitly lists missing section in `Missing Sections` audit column |
| Corrupt JSONL line during replay | Skipped & counted | Increments `SkippedLines` metric; continues cleanly without crashing |
| Process `SIGINT` / `SIGTERM` | Graceful shutdown | Stops enqueueing, cancels contexts without committing fake `COMPLETED`/DLQ transitions (`TripsCircuit(context.Canceled) == false`), waits via `sync.WaitGroup`, flushes WAL, closes sockets |

## 4. High-Traffic Behavior & Scaling Path

> **Scaling path (237 items → millions):** Swap the local WAL for PostgreSQL (`FOR UPDATE SKIP LOCKED`), partition discovery across Kafka/RabbitMQ, move `BoundedSet`/`RateLimiter` to Redis, and serve assets via S3/CDN. **Extending to another storefront:** implement `pipeline.SiteAdapter` structurally in a new `internal/<site>` package (zero imports of `internal/pipeline` required) and wire it in `cmd/crawler/main.go` along with its `AllowedImageHosts()`.
- **Horizontal partitioning**: Partition discovery taxonomies/URL hashes across stateless worker pods backed by a shared queue (Kafka/RabbitMQ) and PostgreSQL (`FOR UPDATE SKIP LOCKED` lease claiming + Redis dedup/locks).
- **Backpressure**: Bounded worker pool + bounded job channel + bulkhead semaphore guarantee CPU/FD/memory stability regardless of upstream latency spikes.
- **No thundering herd**: Equal-jitter exponential backoff + jittered global rate-limit cooldown + single-probe HalfOpen circuit breaker (with probe timeout recovery).
- **Product images at scale (zero VM disk growth)**: For small human-review workbooks (`≤ 500` products), optional `-embed-images` streams deduplicated `160×160` thumbnails purely **in memory** over HTTP/2 (`128 KiB`/image cap, `16 MiB` total batch cap, `2048px` dimension guard, `defer client.CloseIdleConnections()`) and embeds single-cell `twoCellAnchor`s (`from.row == to.row`, sort/filter-safe). Above `MaxEmbedThumbnails = 500` (or when `-embed-images=false`, the default), column `AA` is hidden and exports stay URL-only. For millions-of-runs production workloads, store canonical CDN URLs only — or deduplicate assets in object storage (S3/GCS/MinIO) with lifecycle expiration policies and signed CDN URLs.
- **Observability**: Lock-free atomic counters exposed on `/metrics` (Prometheus exposition format) and `/healthz` (with full HTTP server timeouts) using non-STW `runtime/metrics` for heap telemetry instead of stop-the-world `runtime.ReadMemStats`.

## 5. Memory Leak Prevention & Resource Hygiene

1. **HTTP body draining & closing**: Every `http.Response.Body` drains up to 64 KiB and closes via `defer`, preserving HTTP/2 keep-alive pooling and preventing FD exhaustion.
2. **Response size cap**: `io.LimitReader(resp.Body, maxResponseBytes+1)` prevents unbounded slice allocation.
3. **Bounded LRU deduplication**: `resilience.BoundedSet` (`map` + `container/list`) caps tracked keys at O(`maxSize`) instead of growing forever like a plain Go map.
4. **Streaming I/O end-to-end**: `transport.StreamRawBundles` streams JSONL line-by-line; `export.WriteWorkbook` uses `excelize.StreamWriter` to emit rows incrementally, then `attachNativeHyperlinksAndImages()` reopens the flushed temp workbook via `excelize.OpenFile()` to attach native OOXML `<hyperlink>` elements (external URLs up to 2,079 chars + internal `Location` nav links, Protected-View safe) and optional single-cell thumbnails, followed by `injectCachedFormulaValues()` (writes precomputed numeric `<v>` values beside live `<f>` formulas) before atomic `rename` to the final `.xlsx`.
5. **Timer cleanup**: Every `time.NewTimer` calls `defer t.Stop()` so canceled sleeps never pin timers on the heap.
6. **Goroutine lifecycle**: Every spawned goroutine is tracked by `sync.WaitGroup` and respects `context.Context`. Verified with `go test -race`.

## 6. Data Structures & Algorithms

- **LRU Deduplication Set**: `container/list` + `map[string]*list.Element` → O(1) lookup, insert, move-to-front, and eviction.
- **Token-Bucket Rate Limiter**: O(1) refill calculation with global cooldown floor.
- **Circuit Breaker**: Finite state machine with sliding window halving (O(1) memory, O(1) transition).
- **Transposed Size Chart Matrix Parser**: Converts row-oriented Adidas JP tables (`["ラベルサイズ", "J/2XS", ...]`) into ordered column-wise measurement records (`Sequence #1..N`) in O(rows × cols), preserving exact size sequence.
- **Formula-Injection Sanitizer**: O(1) prefix check neutralizing `=`, `+`, `-`, `@`, `|`, `\t`, `\r`, `\n` in untrusted text exported to Excel.
- **Canonical URL Normalizer**: Strips ephemeral tracking parameters (`pr`, `slot`, `rec`) and validates product IDs against `^[A-Za-z0-9_-]{3,20}$` to prevent path traversal.
- **Sentinel Normalization**: Handles real-world API quirks such as `ratingCount: -99` ("no ratings yet").

## 7. Security & Bot-Protection Note

Raw `net/http` requests to `www.adidas.jp` receive an Akamai Bot Manager `403` interstitial. This repository **deliberately contains zero TLS-fingerprint spoofing, cookie theft, or anti-bot/CAPTCHA bypass logic**. Live dataset acquisition for the assignment was performed politely through a standard, authorized visible Chrome session using the site's own same-origin JSON APIs, and then processed through this Go binary's `-mode replay` pipeline.
