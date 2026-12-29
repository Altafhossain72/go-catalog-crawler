package domain

import (
	"encoding/json"
	"time"
)

// ProductRecord is the normalized, canonical representation of one Adidas JP men's product
// covering every field required by the catalog specification.
type ProductRecord struct {
	// Identity & URL
	ProductID      string `json:"product_id"`
	ModelNumber    string `json:"model_number"`
	ProductURL     string `json:"product_url"`
	SourceTaxonomy string `json:"source_taxonomy"`
	CrawledAt      string `json:"crawled_at"`

	// Core metadata (PDF p.2)
	Breadcrumbs       []string `json:"breadcrumbs"`
	Category          string   `json:"category"`
	Division          string   `json:"division"`
	ProductType       []string `json:"product_types"`
	Gender            string   `json:"gender"`
	SportIDs          []string `json:"sport_ids"`
	ProductName       string   `json:"product_name"`
	Subtitle          string   `json:"subtitle"`
	Color             string   `json:"color"`
	TotalColors       int      `json:"total_colors"`
	Currency          string   `json:"currency"`
	OriginalPriceJPY  int64    `json:"original_price_jpy"`
	SalePriceJPY      int64    `json:"sale_price_jpy"`
	PriceNoVatJPY     int64    `json:"price_no_vat_jpy"`
	SalePercentage    string   `json:"sale_percentage"`
	PrimaryImageURL   string   `json:"primary_image_url"`
	ImageURLs         []string `json:"image_urls"`
	AvailabilityState string   `json:"availability_state"`
	AvailableSizes    []string `json:"available_sizes"`
	AllSizes          []string `json:"all_sizes"`

	// Fit / sense of size & model fit metadata (PDF p.2 & p.5)
	SizeCategory     string     `json:"size_category"`
	SizeChartID      string     `json:"size_chart_id"`
	ModelFitInfo     []ModelFit `json:"model_fit_info"`
	SenseOfSizeLabel string     `json:"sense_of_size_label"` // derived from Fit average rating

	// Description & special functions (PDF p.3)
	DescriptionTitle    string   `json:"description_title"`
	DescriptionSubtitle string   `json:"description_subtitle"`
	DescriptionBullets  []string `json:"description_bullets"`
	DescriptionText     string   `json:"description_text"`
	SpecialFunctions    []string `json:"special_functions"`
	CareInstructions    []string `json:"care_instructions"`

	// Keywords / tags (PDF p.6 — synthesized from live API taxonomy/attributes)
	Keywords []string `json:"keywords"`

	// Size chart tables (PDF p.3 — emphasized most important info!)
	SizeChartTables []SizeChartTable `json:"size_chart_tables"`

	// Coordinated products / Complete The Look (PDF p.2)
	CoordinatedProducts []CoordinatedProduct `json:"coordinated_products"`

	// Reviews summary & sub-rating averages (PDF p.4-5)
	ReviewSummary ReviewSummary `json:"review_summary"`

	// Individual user reviews (PDF p.4-5)
	Reviews []UserReview `json:"reviews"`

	// Data-completeness audit flags (never silently swallow missing sub-resources)
	MissingSections []string `json:"missing_sections,omitempty"`
}

// ModelFit captures on-model height/chest/waist/worn-size metadata from gallery assets.
type ModelFit struct {
	ProductSize string `json:"product_size,omitempty"`
	ModelHeight string `json:"model_height,omitempty"`
	ModelChest  string `json:"model_chest,omitempty"`
	ModelWaist  string `json:"model_waist,omitempty"`
}

// SizeChartTable preserves the ordered sequence of measurements per size (e.g., J/2XS..J/3XL).
type SizeChartTable struct {
	SourceType   string            `json:"source_type"`   // "garment-measurement" (actual product) or "size-guide" (reference)
	SectionTitle string            `json:"section_title"` // e.g., "実寸サイズ", "Tops", "Bottoms"
	ChartID      string            `json:"chart_id"`
	Headers      []string          `json:"headers"` // e.g., ["ラベルサイズ", "胸囲", "うしろ着丈", ...]
	Rows         []SizeMeasurement `json:"rows"`
}

// SizeMeasurement stores one ordered size row with exact key/value measurements.
type SizeMeasurement struct {
	SequenceOrder int               `json:"sequence_order"` // 1-based position preserving original chart sequence
	LabelSize     string            `json:"label_size"`     // e.g., "J/M"
	Measurements  map[string]string `json:"measurements"`   // e.g., {"胸囲": "89 - 92cm", ...}
	OrderedPairs  []string          `json:"ordered_pairs"`  // deterministic "胸囲: 89 - 92cm" order
}

// CoordinatedProduct represents one "Complete The Look" (rec_type="ctl") item.
type CoordinatedProduct struct {
	ProductID        string `json:"product_id"`
	ModelNumber      string `json:"model_number"`
	ProductName      string `json:"product_name"`
	Color            string `json:"color"`
	OriginalPriceJPY int64  `json:"original_price_jpy"`
	SalePriceJPY     int64  `json:"sale_price_jpy"`
	PriceNoVatJPY    int64  `json:"price_no_vat_jpy"`
	Currency         string `json:"currency"`
	ImageURL         string `json:"image_url"`
	ProductURL       string `json:"product_url"`
	RecType          string `json:"rec_type"`
}

// ReviewSummary holds aggregate ratings and Bazaarvoice-equivalent sub-ratings.
// Note: AverageRating / TotalReviewCount / RecommendedCount reflect adidas.jp's global
// syndication stats endpoint; JapaneseAverageRating / JapaneseReviewCount reflect the
// Japan-only storefront figures shown on www.adidas.jp product pages.
type ReviewSummary struct {
	AverageRating         *float64        `json:"average_rating,omitempty"`
	OverallRatingRange    int             `json:"overall_rating_range,omitempty"`
	TotalReviewCount      int             `json:"total_review_count"`
	JapaneseAverageRating *float64        `json:"japanese_average_rating,omitempty"`
	JapaneseReviewCount   int             `json:"japanese_review_count"`
	RecommendedCount      int             `json:"recommended_count"`
	NotRecommendedCount int             `json:"not_recommended_count"`
	RecommendedRatePct  *float64        `json:"recommended_rate_pct,omitempty"`
	HelpfulVoteCount    int             `json:"helpful_vote_count"`
	NotHelpfulVoteCount int             `json:"not_helpful_vote_count"`
	FitRating           *SubRatingValue `json:"fit_rating,omitempty"`
	SizeRating          *SubRatingValue `json:"size_rating,omitempty"`
	LengthRating        *SubRatingValue `json:"length_rating,omitempty"`
	WidthRating         *SubRatingValue `json:"width_rating,omitempty"`
	ComfortRating       *SubRatingValue `json:"comfort_rating,omitempty"`
	QualityRating       *SubRatingValue `json:"quality_rating,omitempty"`
	AISummaryText       string          `json:"ai_summary_text,omitempty"`
}

// SubRatingValue stores one aggregate dimension (Fit, Size, Length, Width, Comfort, Quality).
type SubRatingValue struct {
	ID            string  `json:"id"`
	Label         string  `json:"label"`
	AverageRating float64 `json:"average_rating"`
	ValueRange    int     `json:"value_range"`
	MinLabel      string  `json:"min_label,omitempty"`
	MidLabel      string  `json:"mid_label,omitempty"`
	MaxLabel      string  `json:"max_label,omitempty"`
}

// UserReview stores one individual customer review.
type UserReview struct {
	ReviewID        string `json:"review_id"`
	ReviewerID      string `json:"reviewer_id"` // nickname exposed by API
	Title           string `json:"title"`
	Text            string `json:"text"`
	Rating          int    `json:"rating"`
	RatingRange     int    `json:"rating_range"`
	IsRecommended   *bool  `json:"is_recommended,omitempty"`
	FormattedDate   string `json:"formatted_date"`
	SubmissionTime  string `json:"submission_time"`
	Locale          string `json:"locale"`
	ReviewedColor   string `json:"reviewed_color,omitempty"`
	HelpfulCount    int    `json:"helpful_count"`
	NotHelpfulCount int    `json:"not_helpful_count"`
	// Per-review sub-ratings (customQuestions on API; often empty on migrated storefront)
	FitRating     string `json:"fit_rating,omitempty"`
	LengthRating  string `json:"length_rating,omitempty"`
	QualityRating string `json:"quality_rating,omitempty"`
	ComfortRating string `json:"comfort_rating,omitempty"`
}

// TaxonomySeed is a discovered product stub from the men's listing API.
type TaxonomySeed struct {
	ProductID       string          `json:"product_id"`
	ModelNumber     string          `json:"model_number"`
	ProductURL      string          `json:"product_url"`
	SourceTaxonomy  string          `json:"source_taxonomy"`
	Breadcrumbs     []string        `json:"breadcrumbs"`
	DisplayName     string          `json:"display_name"`
	SubTitle        string          `json:"sub_title"`
	Division        string          `json:"division"`
	Category        string          `json:"category"`
	Sport           string          `json:"sport"`
	PriceJPY        int64           `json:"price_jpy"`
	SalePriceJPY    int64           `json:"sale_price_jpy"`
	SalePercentage  string          `json:"sale_percentage"`
	AvailableSizes  []string        `json:"available_sizes"`
	EcomTech        []string        `json:"ecom_technologies"`
	Sustainability  []string        `json:"sustainability"`
	GenericType     []string        `json:"generic_product_type"`
	PrimaryImageURL string          `json:"primary_image_url"`
	Rating          *float64        `json:"rating,omitempty"`
	RatingCount     int             `json:"rating_count"`
	Unisex          bool            `json:"unisex"`
	RawJSON         json.RawMessage `json:"raw_json,omitempty"`
}

// CrawlJob tracks durable workflow state, optimistic version, and owner lease for one product.
type CrawlJob struct {
	ProductID      string     `json:"product_id"`
	SourceTaxonomy string     `json:"source_taxonomy"`
	Status         JobStatus  `json:"status"`
	Version        int64      `json:"version"`
	Attempts       int        `json:"attempts"`
	ClaimOwner     string     `json:"claim_owner,omitempty"`
	LeaseUntil     *time.Time `json:"lease_until,omitempty"`
	LastErrorClass ErrorClass `json:"last_error_class,omitempty"`
	LastError      string     `json:"last_error,omitempty"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// RawBundle holds raw API JSON payloads captured for one product (used by replay mode & audit).
type RawBundle struct {
	ProductID       string            `json:"product_id"`
	ModelNumber     string            `json:"model_number,omitempty"`
	SourceTaxonomy  string            `json:"source_taxonomy,omitempty"`
	CapturedAt      string            `json:"captured_at,omitempty"`
	TaxonomyItem    json.RawMessage   `json:"taxonomy_item,omitempty"`
	Breadcrumbs     []string          `json:"breadcrumbs,omitempty"`
	Detail          json.RawMessage   `json:"detail,omitempty"`
	Availability    json.RawMessage   `json:"availability,omitempty"`
	SizeChartID     string            `json:"size_chart_id,omitempty"`
	SizeChart       json.RawMessage   `json:"size_chart,omitempty"`
	Recommendations json.RawMessage   `json:"recommendations,omitempty"`
	ReviewStats     json.RawMessage   `json:"review_stats,omitempty"`
	Reviews         json.RawMessage   `json:"reviews,omitempty"`
	ReviewsEN       json.RawMessage   `json:"reviews_en,omitempty"`
	SubErrors       map[string]string `json:"sub_errors,omitempty"`
}
