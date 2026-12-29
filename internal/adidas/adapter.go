package adidas

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Altafhossain72/go-catalog-crawler/internal/domain"
)

// Adapter implements pipeline.SiteAdapter structurally for www.adidas.jp.
// It has zero dependency on internal/pipeline.
type Adapter struct{}

// NewAdapter returns the adidas Japan storefront adapter.
func NewAdapter() Adapter { return Adapter{} }

// Name identifies this storefront adapter in logs and telemetry.
func (Adapter) Name() string { return "adidas-jp" }

// AllowedImageHosts returns the CDN hosts permitted for optional thumbnail embedding.
func (Adapter) AllowedImageHosts() []string { return []string{"assets.adidas.com"} }

// SanitizeID validates adidas product IDs against path-traversal patterns.
func (Adapter) SanitizeID(raw string) (string, error) { return SanitizeProductID(raw) }

// ListURL builds the paginated adidas.jp taxonomy discovery URL.
func (Adapter) ListURL(baseURL, query string, start int) string {
	return TaxonomyURL(baseURL, query, start)
}

// ParseListPage decodes one taxonomy discovery page.
func (Adapter) ParseListPage(baseURL, query string, body []byte) ([]domain.TaxonomySeed, int, int, error) {
	return ParseTaxonomyResponse(baseURL, query, body)
}

// FetchBundle fetches the core detail endpoint plus optional enrichment APIs for one product.
// Calls onSubErr for non-fatal sub-resource errors so the pipeline handles shutdown/WAF aborts.
func (Adapter) FetchBundle(
	ctx context.Context,
	baseURL string,
	reviewsPerPage int,
	fetch func(ctx context.Context, rawURL string, headers map[string]string) ([]byte, error),
	seed domain.TaxonomySeed,
	onSubErr func(name string, err error) (abort bool),
) (domain.RawBundle, error, bool) {
	bundle := domain.RawBundle{
		ProductID:      seed.ProductID,
		ModelNumber:    seed.ModelNumber,
		SourceTaxonomy: seed.SourceTaxonomy,
		CapturedAt:     time.Now().UTC().Format(time.RFC3339),
		TaxonomyItem:   seed.RawJSON, // preserve original camelCase JSON from taxonomy response
		Breadcrumbs:    seed.Breadcrumbs,
		SubErrors:      make(map[string]string),
	}

	// 1. Required core call: product detail
	detailURL := DetailURL(baseURL, seed.ProductID)
	detailBody, err := fetch(ctx, detailURL, map[string]string{"context": "PDP"})
	if err != nil {
		return bundle, err, false
	}
	bundle.Detail = detailBody

	// Fail fast on corrupt detail JSON rather than firing 5 wasted enrichment calls.
	var peek struct {
		ModelNumber  string `json:"model_number"`
		Division     string `json:"division"`
		SizeCategory string `json:"size_category"`
		ProductName  string `json:"product_name"`
	}
	if uErr := json.Unmarshal(detailBody, &peek); uErr != nil {
		return bundle, domain.NewError(domain.ErrClassParse, detailURL, "decode detail JSON", uErr), false
	}
	if peek.ModelNumber != "" {
		bundle.ModelNumber = peek.ModelNumber
	}

	checkSub := func(name string, subErr error) bool {
		if onSubErr != nil && onSubErr(name, subErr) {
			return true
		}
		bundle.SubErrors[name] = subErr.Error()
		return false
	}

	if ctx.Err() != nil {
		return bundle, ctx.Err(), false
	}

	// 2. Availability
	if av, aErr := fetch(ctx, AvailabilityURL(baseURL, seed.ProductID), nil); aErr == nil {
		bundle.Availability = av
	} else if checkSub("availability", aErr) {
		return bundle, nil, true
	}

	// 3. Size Chart
	chartID := InferSizeChartID(peek.Division, peek.SizeCategory, seed.GenericType, peek.ProductName)
	bundle.SizeChartID = chartID
	if chartID != "" {
		if _, idErr := SanitizeSizeChartID(chartID); idErr == nil {
			if sc, scErr := fetch(ctx, SizeChartURL(baseURL, chartID, seed.ProductID), nil); scErr == nil {
				bundle.SizeChart = sc
			} else if checkSub("size_chart", scErr) {
				return bundle, nil, true
			}
		}
	}

	// 4. Coordinated products (CTL)
	if recBody, rErr := fetch(ctx, RecommendationsURL(baseURL, seed.ProductID), nil); rErr == nil {
		bundle.Recommendations = recBody
	} else if checkSub("recommendations", rErr) {
		return bundle, nil, true
	}

	// 5. Reviews stats & individual reviews (ja_JP primary; en_US fallback when ja_JP returns 0)
	if bundle.ModelNumber != "" {
		if safeModel, mErr := SanitizeModelNumber(bundle.ModelNumber); mErr == nil {
			var totalReviewCount int
			if stBody, sErr := fetch(ctx, ReviewStatsURL(baseURL, seed.ProductID, safeModel), nil); sErr == nil {
				bundle.ReviewStats = stBody
				var st struct {
					TotalReviewCount int `json:"total_review_count"`
				}
				if json.Unmarshal(stBody, &st) == nil {
					totalReviewCount = st.TotalReviewCount
				}
			} else if checkSub("review_stats", sErr) {
				return bundle, nil, true
			}
			if rvBody, rvErr := fetch(ctx, ReviewsURL(baseURL, safeModel, reviewsPerPage, 0, "ja_JP"), nil); rvErr == nil {
				bundle.Reviews = rvBody
				var rv struct {
					TotalResults int               `json:"totalResults"`
					Reviews      []json.RawMessage `json:"reviews"`
				}
				needEN := totalReviewCount > 0
				if json.Unmarshal(rvBody, &rv) == nil && (rv.TotalResults > 0 || len(rv.Reviews) > 0) {
					needEN = false
				}
				if needEN {
					if enBody, enErr := fetch(ctx, ReviewsURL(baseURL, safeModel, reviewsPerPage, 0, "en_US"), nil); enErr == nil {
						bundle.ReviewsEN = enBody
					} else if checkSub("reviews_en", enErr) {
						return bundle, nil, true
					}
				}
			} else if checkSub("reviews", rvErr) {
				return bundle, nil, true
			}
		}
	}

	return bundle, nil, false
}

// ParseBundle delegates to the adidas.jp JSON bundle parser.
func (Adapter) ParseBundle(baseURL string, b domain.RawBundle) (domain.ProductRecord, error) {
	return ParseBundle(baseURL, b)
}

// ShouldExclude filters non-human pet-wear accessories surfaced by adidas.jp's /men/ taxonomy.
func (Adapter) ShouldExclude(rec domain.ProductRecord) (bool, string) {
	if IsPetWear(rec) {
		return true, "excluded non-men pet-wear accessory"
	}
	return false, ""
}
