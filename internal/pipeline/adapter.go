package pipeline

import (
	"context"

	"github.com/Altafhossain72/go-catalog-crawler/internal/domain"
)

// SiteAdapter isolates site-specific URLs, parsing, bundle assembly, and catalog exclusion rules.
// Adding a new storefront (e.g. Nike, Uniqlo) only requires implementing this interface in a new
// internal/<site> package without touching resilience, transport, WAL store, or orchestration.
//
// Implementations rely on Go structural typing and do NOT need to import internal/pipeline.
type SiteAdapter interface {
	Name() string
	SanitizeID(raw string) (string, error)
	ListURL(baseURL, query string, start int) string
	ParseListPage(baseURL, query string, body []byte) (seeds []domain.TaxonomySeed, total int, viewSize int, err error)
	FetchBundle(
		ctx context.Context,
		baseURL string,
		reviewsPerPage int,
		fetch func(ctx context.Context, rawURL string, headers map[string]string) ([]byte, error),
		seed domain.TaxonomySeed,
		onSubErr func(name string, err error) (abort bool),
	) (bundle domain.RawBundle, fatalErr error, aborted bool)
	ParseBundle(baseURL string, b domain.RawBundle) (domain.ProductRecord, error)
	ShouldExclude(rec domain.ProductRecord) (exclude bool, reason string)
}
