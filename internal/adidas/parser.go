package adidas

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/Altafhossain72/go-catalog-crawler/internal/domain"
)

var adidasTransformRe = regexp.MustCompile(`^(https://assets\.adidas\.com/images/)[wh]_\d+[^/]*/(.+)$`)

// canonicalImageKey normalizes Cloudinary/Scene7 resize transforms (e.g. w_600 vs w_1200)
// so duplicate thumbnail and gallery URLs for the same underlying asset collapse to one entry.
func canonicalImageKey(u string) string {
	return adidasTransformRe.ReplaceAllString(u, "$1_/$2")
}

// hasJSON reports whether a json.RawMessage contains a non-empty, non-null JSON value.
// Crucial because json.Unmarshal sets null fields to []byte("null") (len == 4 > 0).
func hasJSON(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) > 0 && !bytes.Equal(t, []byte("null"))
}

// --- Raw JSON wire structs matching live www.adidas.jp responses ---

type taxonomyResponse struct {
	Breadcrumbs []struct {
		Text string `json:"text"`
		Link string `json:"link"`
		Type string `json:"type"`
	} `json:"breadcrumbs"`
	ItemList struct {
		Count    int               `json:"count"`
		ViewSize int               `json:"viewSize"`
		StartIdx int               `json:"startIndex"`
		Items    []json.RawMessage `json:"items"`
	} `json:"itemList"`
}

type taxonomyItemRaw struct {
	ProductID          string   `json:"productId"`
	ModelID            string   `json:"modelId"`
	DisplayName        string   `json:"displayName"`
	SubTitle           string   `json:"subTitle"`
	Link               string   `json:"link"`
	Division           string   `json:"division"`
	Category           string   `json:"category"`
	Sport              string   `json:"sport"`
	Price              float64  `json:"price"`
	SalePrice          float64  `json:"salePrice"`
	SalePercentage     string   `json:"salePercentage"`
	AvailableSizes     []string `json:"availableSizes"`
	EcomTechnologies   []string `json:"ecomTechnologies"`
	Sustainability     []string `json:"sustainability"`
	GenericProductType []string `json:"genericProductType"`
	Unisex             bool     `json:"unisex"`
	Rating             *float64 `json:"rating"`
	RatingCount        int      `json:"ratingCount"`
	Image              struct {
		Src string `json:"src"`
	} `json:"image"`
}

type detailResponse struct {
	ProductID       string            `json:"product_id"`
	ProductName     string            `json:"product_name"`
	ProductURL      string            `json:"product_url"`
	ModelNumber     string            `json:"model_number"`
	Subtitle        string            `json:"subtitle"`
	Color           string            `json:"color"`
	TotalColors     int               `json:"total_colors"`
	Category        string            `json:"category"`
	Division        string            `json:"division"`
	Gender          string            `json:"gender"`
	SizeCategory    string            `json:"size_category"`
	PLPURL          string            `json:"plp_url"`
	OriginalPrice   float64           `json:"original_price"`
	DisplayCurrency string            `json:"display_currency"`
	Collections     []string          `json:"collections"`
	ProductTypes    []string          `json:"product_types"`
	SportIDs        []string          `json:"sport_ids"`
	Features        []json.RawMessage `json:"features"`
	Variations      []struct {
		SKU  string `json:"sku"`
		Size string `json:"size"`
	} `json:"variations"`
	Pricing struct {
		Info []struct {
			Value      float64 `json:"value"`
			ValueNoVat float64 `json:"value_no_vat"`
			Type       string  `json:"type"`
		} `json:"info"`
	} `json:"pricing"`
	Description struct {
		Title      string            `json:"title"`
		Subtitle   string            `json:"subtitle"`
		Text       string            `json:"text"`
		Bullets    []string          `json:"bullets"`
		Highlights []json.RawMessage `json:"highlights"`
	} `json:"description"`
	MaterialCare struct {
		Care struct {
			Instructions []struct {
				Code        string `json:"code"`
				Description string `json:"description"`
			} `json:"instructions"`
			ExtraInstructions []string `json:"extra_instructions"`
		} `json:"care"`
	} `json:"material_care"`
	Embedded struct {
		ThumbnailImage struct {
			Href string `json:"href"`
		} `json:"thumbnail_image"`
		GalleryMedia []struct {
			Type  string `json:"type"`
			Small struct {
				Href string `json:"href"`
			} `json:"small"`
			Large struct {
				Href string `json:"href"`
			} `json:"large"`
			SizeAndFitInformation []struct {
				ProductSize string `json:"product_size"`
				ModelHeight string `json:"model_height"`
				ModelChest  string `json:"model_chest"`
				ModelWaist  string `json:"model_waist"`
			} `json:"size_and_fit_information"`
		} `json:"gallery_media"`
	} `json:"_embedded"`
}

type availabilityResponse struct {
	ID                 string `json:"id"`
	AvailabilityStatus string `json:"availability_status"`
	VariationList      []struct {
		SKU                string `json:"sku"`
		Size               string `json:"size"`
		Availability       int    `json:"availability"`
		AvailabilityStatus string `json:"availability_status"`
	} `json:"variation_list"`
}

type sizeChartResponse struct {
	Sections []struct {
		Name      string `json:"name"`
		Component struct {
			Title string     `json:"title"`
			Table [][]string `json:"table"` // populated for "garment-measurement" (実寸サイズ)
			Items []struct {
				Title string     `json:"title"`
				Table [][]string `json:"table"` // populated for "size-guide" (メンズ参考サイズ)
			} `json:"items"`
		} `json:"component"`
	} `json:"sections"`
}

type recommendationsResponse struct {
	Total    int `json:"total"`
	Embedded struct {
		Products []struct {
			ProductID       string  `json:"product_id"`
			ModelNumber     string  `json:"model_number"`
			ProductName     string  `json:"product_name"`
			ProductURL      string  `json:"product_url"`
			Color           string  `json:"color"`
			OriginalPrice   float64 `json:"original_price"`
			DiscountPrice   float64 `json:"discount_price"`
			DisplayCurrency string  `json:"display_currency"`
			RecType         string  `json:"rec_type"`
			Pricing         struct {
				Info []struct {
					Value      float64 `json:"value"`
					ValueNoVat float64 `json:"value_no_vat"`
					Type       string  `json:"type"`
				} `json:"info"`
			} `json:"pricing"`
			Embedded struct {
				ThumbnailImage struct {
					Href string `json:"href"`
				} `json:"thumbnail_image"`
			} `json:"_embedded"`
		} `json:"products"`
	} `json:"_embedded"`
}

type reviewStatsResponse struct {
	TotalReviewCount    int     `json:"total_review_count"`
	AverageOverall      float64 `json:"average_overall_rating"`
	OverallRatingRange  int     `json:"overall_rating_range"`
	RecommendedCount    int     `json:"recommended_count"`
	NotRecommendedCount int     `json:"not_recommended_count"`
	HelpfulVoteCount    int     `json:"helpful_vote_count"`
	NotHelpfulVoteCount int     `json:"not_helpful_vote_count"`
	RatingsAverages     []struct {
		ID            string  `json:"id"`
		Label         string  `json:"label"`
		AverageRating float64 `json:"average_rating"`
		ValueRange    int     `json:"value_range"`
		MinLabel      string  `json:"min_label"`
		MidLabel      string  `json:"mid_label"`
		MaxLabel      string  `json:"max_label"`
	} `json:"ratings_averages"`
}

type reviewsResponse struct {
	TotalResults int `json:"totalResults"`
	Reviews      []struct {
		ID              string  `json:"id"`
		UserNickname    string  `json:"userNickname"`
		Title           *string `json:"title"`
		FormattedDate   string  `json:"formattedDate"`
		SubmissionTime  string  `json:"submissionTime"`
		Text            string  `json:"text"`
		IsRecommended   *bool   `json:"isRecommended"`
		Rating          int     `json:"rating"`
		RatingRange     int     `json:"ratingRange"`
		Locale          string  `json:"locale"`
		Color           string  `json:"color"`
		PositiveCount   int     `json:"positiveFeedbackCount"`
		NegativeCount   int     `json:"negativeFeedbackCount"`
		CustomQuestions []struct {
			ID             string `json:"id"`
			Label          string `json:"label"`
			DimensionLabel string `json:"dimensionLabel"`
			Value          string `json:"value"`
			ValueLabel     string `json:"valueLabel"`
		} `json:"customQuestions"`
	} `json:"reviews"`
	ReviewSummaries *struct {
		Summary string `json:"summary"`
	} `json:"reviewSummaries"`
}

// ParseTaxonomyResponse parses one page of Adidas JP taxonomy listing API,
// keeping raw item JSON intact so downstream Bundle parsing never loses fields.
func ParseTaxonomyResponse(baseURL, query string, data []byte) (seeds []domain.TaxonomySeed, totalCount int, viewSize int, err error) {
	var resp taxonomyResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, 0, 0, domain.NewError(domain.ErrClassParse, "", "decode taxonomy JSON", err)
	}
	crumbs := make([]string, 0, len(resp.Breadcrumbs)+1)
	crumbs = append(crumbs, "トップ")
	for _, b := range resp.Breadcrumbs {
		if t := strings.TrimSpace(b.Text); t != "" {
			crumbs = append(crumbs, t)
		}
	}
	seeds = make([]domain.TaxonomySeed, 0, len(resp.ItemList.Items))
	for _, raw := range resp.ItemList.Items {
		s, parseErr := ParseTaxonomyItem(baseURL, query, crumbs, raw)
		if parseErr != nil {
			continue
		}
		s.RawJSON = append(json.RawMessage(nil), raw...)
		seeds = append(seeds, s)
	}
	return seeds, resp.ItemList.Count, resp.ItemList.ViewSize, nil
}

// ParseTaxonomyItem parses one taxonomy item raw JSON object.
func ParseTaxonomyItem(baseURL, query string, crumbs []string, raw []byte) (domain.TaxonomySeed, error) {
	var it taxonomyItemRaw
	if err := json.Unmarshal(raw, &it); err != nil {
		return domain.TaxonomySeed{}, domain.NewError(domain.ErrClassParse, "", "decode taxonomy item", err)
	}
	pid, err := SanitizeProductID(it.ProductID)
	if err != nil {
		return domain.TaxonomySeed{}, domain.NewError(domain.ErrClassParse, "", "invalid product id in taxonomy item", err)
	}
	// Normalize sentinel ratingCount (-99 indicates "no reviews yet" on www.adidas.jp).
	ratingCount := it.RatingCount
	if ratingCount < 0 {
		ratingCount = 0
	}
	var rating *float64
	if it.Rating != nil && *it.Rating > 0 {
		v := *it.Rating
		rating = &v
	}
	return domain.TaxonomySeed{
		ProductID:       pid,
		ModelNumber:     strings.TrimSpace(it.ModelID),
		ProductURL:      CanonicalProductURL(baseURL, it.Link),
		SourceTaxonomy:  query,
		Breadcrumbs:     append([]string(nil), crumbs...),
		DisplayName:     strings.TrimSpace(it.DisplayName),
		SubTitle:        strings.TrimSpace(it.SubTitle),
		Division:        strings.TrimSpace(it.Division),
		Category:        strings.TrimSpace(it.Category),
		Sport:           strings.TrimSpace(it.Sport),
		PriceJPY:        int64(math.Round(it.Price)),
		SalePriceJPY:    int64(math.Round(it.SalePrice)),
		SalePercentage:  strings.TrimSpace(it.SalePercentage),
		AvailableSizes:  cleanSizes(it.AvailableSizes),
		EcomTech:        it.EcomTechnologies,
		Sustainability:  it.Sustainability,
		GenericType:     it.GenericProductType,
		PrimaryImageURL: SanitizeMediaURL(it.Image.Src),
		Rating:          rating,
		RatingCount:     ratingCount,
		Unisex:          it.Unisex,
	}, nil
}

// ParseBundle transforms a RawBundle into a canonical ProductRecord.
// Uses hasJSON so explicit JSON "null" fields properly record MissingSections.
func ParseBundle(baseURL string, b domain.RawBundle) (domain.ProductRecord, error) {
	pid, err := SanitizeProductID(b.ProductID)
	if err != nil {
		return domain.ProductRecord{}, domain.NewError(domain.ErrClassParse, "", "invalid bundle product_id", err)
	}

	crawledAt := b.CapturedAt
	if crawledAt == "" {
		crawledAt = time.Now().UTC().Format(time.RFC3339)
	}

	rec := domain.ProductRecord{
		ProductID:      pid,
		ModelNumber:    strings.TrimSpace(b.ModelNumber),
		SourceTaxonomy: b.SourceTaxonomy,
		CrawledAt:      crawledAt,
		Currency:       "JPY",
	}

	var seed domain.TaxonomySeed
	var taxJPRating *float64
	var taxJPCount int
	if hasJSON(b.TaxonomyItem) {
		var rawTax taxonomyItemRaw
		if json.Unmarshal(b.TaxonomyItem, &rawTax) == nil {
			if rawTax.Rating != nil && *rawTax.Rating > 0 {
				v := math.Round(*rawTax.Rating*100) / 100
				taxJPRating = &v
			}
			if rawTax.RatingCount > 0 {
				taxJPCount = rawTax.RatingCount
			}
		}
		if s, sErr := ParseTaxonomyItem(baseURL, b.SourceTaxonomy, b.Breadcrumbs, b.TaxonomyItem); sErr == nil {
			seed = s
			rec.ProductURL = s.ProductURL
			rec.ProductName = s.DisplayName
			rec.Subtitle = s.SubTitle
			rec.Category = s.Category
			rec.Division = s.Division
			rec.OriginalPriceJPY = s.PriceJPY
			rec.SalePriceJPY = s.SalePriceJPY
			rec.SalePercentage = s.SalePercentage
			rec.PrimaryImageURL = s.PrimaryImageURL
			rec.AvailableSizes = s.AvailableSizes
			rec.Breadcrumbs = s.Breadcrumbs
			if rec.ModelNumber == "" {
				rec.ModelNumber = s.ModelNumber
			}
		}
	}
	if len(rec.Breadcrumbs) == 0 && len(b.Breadcrumbs) > 0 {
		rec.Breadcrumbs = append([]string(nil), b.Breadcrumbs...)
	}

	// 1. Detail payload
	var features, collections, productTypes, sportIDs []string
	if hasJSON(b.Detail) {
		var d detailResponse
		if err := json.Unmarshal(b.Detail, &d); err != nil {
			return rec, domain.NewError(domain.ErrClassParse, DetailURL(baseURL, pid), "decode detail JSON", err)
		}
		if d.ModelNumber != "" {
			rec.ModelNumber = strings.TrimSpace(d.ModelNumber)
		}
		if d.ProductName != "" {
			rec.ProductName = strings.TrimSpace(d.ProductName)
		}
		if d.ProductURL != "" {
			if u := CanonicalProductURL(baseURL, d.ProductURL); u != "" {
				rec.ProductURL = u
			}
		}
		if d.Subtitle != "" {
			rec.Subtitle = strings.TrimSpace(d.Subtitle)
		}
		if d.Category != "" {
			rec.Category = strings.TrimSpace(d.Category)
		}
		if d.Division != "" {
			rec.Division = strings.TrimSpace(d.Division)
		}
		rec.Gender = strings.TrimSpace(d.Gender)
		rec.SizeCategory = strings.TrimSpace(d.SizeCategory)
		rec.Color = strings.TrimSpace(d.Color)
		rec.TotalColors = d.TotalColors
		if d.DisplayCurrency != "" {
			rec.Currency = strings.TrimSpace(d.DisplayCurrency)
		}
		features = extractFeatures(d.Features)
		collections = d.Collections
		productTypes = d.ProductTypes
		sportIDs = d.SportIDs
		rec.ProductType = productTypes
		rec.SportIDs = sportIDs

		if d.OriginalPrice > 0 {
			rec.OriginalPriceJPY = int64(math.Round(d.OriginalPrice))
		}
		var origNoVat, saleNoVat int64
		var hasSale bool
		for _, p := range d.Pricing.Info {
			typ := strings.ToUpper(strings.TrimSpace(p.Type))
			switch typ {
			case "ORIGINAL":
				if p.Value > 0 {
					rec.OriginalPriceJPY = int64(math.Round(p.Value))
					origNoVat = int64(math.Round(p.ValueNoVat))
				}
			case "SALE", "CURRENT":
				if p.Value > 0 {
					rec.SalePriceJPY = int64(math.Round(p.Value))
					saleNoVat = int64(math.Round(p.ValueNoVat))
					hasSale = true
				}
			}
		}
		if hasSale && saleNoVat > 0 {
			rec.PriceNoVatJPY = saleNoVat
		} else if origNoVat > 0 {
			rec.PriceNoVatJPY = origNoVat
		}
		if rec.SalePriceJPY == 0 {
			rec.SalePriceJPY = rec.OriginalPriceJPY
		}

		// Sizes from variations
		for _, v := range d.Variations {
			if sz := strings.TrimSpace(v.Size); sz != "" && !strings.EqualFold(sz, "hidden") {
				rec.AllSizes = append(rec.AllSizes, sz)
			}
		}

		// Images & model fit info (deduplicate by canonical asset path so w_600 thumb and w_1200 gallery collapse)
		imgIdx := make(map[string]int)
		addImg := func(raw string, preferUpgrade bool) {
			u := SanitizeMediaURL(raw)
			if u == "" {
				return
			}
			key := canonicalImageKey(u)
			if idx, ok := imgIdx[key]; !ok {
				imgIdx[key] = len(rec.ImageURLs)
				rec.ImageURLs = append(rec.ImageURLs, u)
			} else if preferUpgrade {
				// Prefer full-res gallery asset (e.g. w_1200) over thumbnail (w_600) at the same slot.
				rec.ImageURLs[idx] = u
			}
		}
		addImg(d.Embedded.ThumbnailImage.Href, false)
		fitSeen := make(map[string]struct{})
		for _, m := range d.Embedded.GalleryMedia {
			if strings.EqualFold(m.Type, "image") {
				if SanitizeMediaURL(m.Large.Href) != "" {
					addImg(m.Large.Href, true)
				} else {
					addImg(m.Small.Href, false)
				}
			}
			for _, sf := range m.SizeAndFitInformation {
				if sf.ProductSize == "" && sf.ModelHeight == "" && sf.ModelChest == "" && sf.ModelWaist == "" {
					continue
				}
				key := sf.ProductSize + "|" + sf.ModelHeight + "|" + sf.ModelChest + "|" + sf.ModelWaist
				if _, ok := fitSeen[key]; !ok {
					fitSeen[key] = struct{}{}
					rec.ModelFitInfo = append(rec.ModelFitInfo, domain.ModelFit{
						ProductSize: strings.TrimSpace(sf.ProductSize),
						ModelHeight: strings.TrimSpace(sf.ModelHeight),
						ModelChest:  strings.TrimSpace(sf.ModelChest),
						ModelWaist:  strings.TrimSpace(sf.ModelWaist),
					})
				}
			}
		}
		if len(rec.ImageURLs) > 0 {
			// Keep PrimaryImageURL in exact sync with ProductImages!F (Is Primary = TRUE),
			// including any w_600 -> w_1200 upgrade from gallery_media.
			rec.PrimaryImageURL = rec.ImageURLs[0]
		}

		rec.DescriptionTitle = strings.TrimSpace(d.Description.Title)
		rec.DescriptionSubtitle = strings.TrimSpace(d.Description.Subtitle)
		rec.DescriptionText = strings.TrimSpace(d.Description.Text)
		rec.DescriptionBullets = trimSlice(d.Description.Bullets)
		rec.SpecialFunctions = BuildKeywords(features, extractHighlights(d.Description.Highlights), FormatTechSlice(seed.EcomTech))

		for _, ci := range d.MaterialCare.Care.Instructions {
			if desc := strings.TrimSpace(ci.Description); desc != "" {
				rec.CareInstructions = append(rec.CareInstructions, desc)
			}
		}
		rec.CareInstructions = append(rec.CareInstructions, trimSlice(d.MaterialCare.Care.ExtraInstructions)...)

		// Storefront /men/ apparel listing occasionally surfaces accessory items (e.g. ペットウエア)
		// whose own plp_url starts with "アクセサリー-". Reflect that accurately in Breadcrumbs.
		if strings.EqualFold(rec.Division, "accessories") && strings.Contains(d.PLPURL, "アクセサリー") {
			bc := []string{"トップ", "メンズ", "アクセサリー"}
			if len(productTypes) > 0 {
				bc = append(bc, productTypes[0])
			}
			rec.Breadcrumbs = bc
		} else if len(rec.Breadcrumbs) == 0 && d.PLPURL != "" {
			rec.Breadcrumbs = []string{"トップ", "メンズ", strings.TrimSpace(d.PLPURL)}
		}
	} else {
		rec.MissingSections = append(rec.MissingSections, "detail")
	}

	// 2. Availability / in-stock sizes (PREVIEW items are NOT yet purchasable stock!)
	if hasJSON(b.Availability) {
		var av availabilityResponse
		if err := json.Unmarshal(b.Availability, &av); err == nil {
			rec.AvailabilityState = strings.TrimSpace(av.AvailabilityStatus)
			isPreview := strings.EqualFold(rec.AvailabilityState, "PREVIEW")
			inStock := make([]string, 0, len(av.VariationList))
			all := make([]string, 0, len(av.VariationList))
			for _, v := range av.VariationList {
				sz := strings.TrimSpace(v.Size)
				if sz == "" || strings.EqualFold(sz, "hidden") {
					continue
				}
				all = append(all, sz)
				if !isPreview && strings.EqualFold(v.AvailabilityStatus, "IN_STOCK") {
					inStock = append(inStock, sz)
				}
			}
			if len(inStock) > 0 {
				rec.AvailableSizes = inStock
			} else {
				rec.AvailableSizes = nil
			}
			if len(all) > 0 {
				rec.AllSizes = all
			}
		} else {
			rec.MissingSections = append(rec.MissingSections, "availability_parse_error")
		}
	} else {
		rec.MissingSections = append(rec.MissingSections, "availability")
	}

	// 3. Size chart tables — prioritizes product-specific "garment-measurement" (実寸サイズ)!
	rec.SizeChartID = strings.TrimSpace(b.SizeChartID)
	if hasJSON(b.SizeChart) {
		tables, scErr := ParseSizeChartForProduct(rec.SizeChartID, rec.SizeCategory, b.SizeChart)
		if scErr == nil {
			rec.SizeChartTables = tables
			if len(tables) == 0 {
				rec.MissingSections = append(rec.MissingSections, "size_chart_empty")
			} else if strings.EqualFold(rec.Division, "clothing") {
				hasGM := false
				for _, tbl := range tables {
					if tbl.SourceType == "garment-measurement" {
						hasGM = true
						break
					}
				}
				if !hasGM {
					rec.MissingSections = append(rec.MissingSections, "garment_measurement_unavailable")
				}
			}
		} else {
			rec.MissingSections = append(rec.MissingSections, "size_chart_parse_error")
		}
	} else if rec.SizeChartID != "" {
		rec.MissingSections = append(rec.MissingSections, "size_chart")
	} else {
		rec.MissingSections = append(rec.MissingSections, "size_chart_not_applicable")
	}

	// 4. Coordinated products (CTL only — exclude generic YMAL recommendations)
	if hasJSON(b.Recommendations) {
		ctl, rErr := ParseRecommendations(baseURL, b.Recommendations)
		if rErr == nil {
			rec.CoordinatedProducts = ctl
		} else {
			rec.MissingSections = append(rec.MissingSections, "ctl_parse_error")
		}
	} else {
		rec.MissingSections = append(rec.MissingSections, "coordinated_products")
	}

	// 5. Review statistics + sub-ratings (Fit, Size, Length, Width, Comfort, Quality)
	if hasJSON(b.ReviewStats) {
		summary, sErr := ParseReviewStats(b.ReviewStats)
		if sErr == nil {
			rec.ReviewSummary = summary
			if summary.FitRating != nil {
				rec.SenseOfSizeLabel = FormatSenseOfSize(
					summary.FitRating.AverageRating,
					summary.FitRating.MinLabel,
					summary.FitRating.MaxLabel,
				)
			} else if summary.SizeRating != nil {
				rec.SenseOfSizeLabel = FormatSenseOfSize(
					summary.SizeRating.AverageRating,
					summary.SizeRating.MinLabel,
					summary.SizeRating.MaxLabel,
				)
			}
		} else {
			rec.MissingSections = append(rec.MissingSections, "review_stats_parse_error")
		}
	} else {
		rec.MissingSections = append(rec.MissingSections, "review_stats")
	}
	if taxJPRating != nil {
		rec.ReviewSummary.JapaneseAverageRating = taxJPRating
	}
	if taxJPCount > 0 && rec.ReviewSummary.JapaneseReviewCount == 0 {
		rec.ReviewSummary.JapaneseReviewCount = taxJPCount
	}

	// 6. Individual reviews (ja_JP primary, fallback en* if ja is empty)
	if hasJSON(b.Reviews) {
		revs, totalJa, aiSummary, rErr := ParseReviews(b.Reviews)
		if rErr == nil {
			rec.Reviews = append(rec.Reviews, revs...)
			rec.ReviewSummary.JapaneseReviewCount = totalJa
			if aiSummary != "" {
				rec.ReviewSummary.AISummaryText = aiSummary
			}
		} else {
			rec.MissingSections = append(rec.MissingSections, "reviews_parse_error")
		}
	}
	if hasJSON(b.ReviewsEN) && len(rec.Reviews) == 0 {
		revs, _, aiSummary, rErr := ParseReviews(b.ReviewsEN)
		if rErr == nil {
			rec.Reviews = append(rec.Reviews, revs...)
			if rec.ReviewSummary.AISummaryText == "" && aiSummary != "" {
				rec.ReviewSummary.AISummaryText = aiSummary
			}
		}
	}

	// 7. Keywords (PDF p.6: comma-separated inside one column).
	// Drop raw English division slug (clothing/shoes/accessories) and normalize tech/sport labels.
	var plpTags []string
	if hasJSON(b.Detail) {
		var dMini struct {
			PLPURL string `json:"plp_url"`
		}
		if json.Unmarshal(b.Detail, &dMini) == nil && dMini.PLPURL != "" {
			for _, tok := range strings.Split(dMini.PLPURL, "-") {
				t := strings.TrimSpace(tok)
				if t != "" && !strings.EqualFold(t, "メンズ") && !strings.EqualFold(t, "Y") && t != "3" {
					plpTags = append(plpTags, t)
				}
			}
		}
	}
	rec.Keywords = BuildKeywords(
		stripRootBreadcrumb(rec.Breadcrumbs),
		productTypes,
		plpTags,
		FormatSportSlice(sportIDs),
		collections,
		seed.GenericType,
		FormatTechSlice(seed.EcomTech),
		seed.Sustainability,
		[]string{rec.Category, rec.Color},
	)

	if rec.ProductName == "" {
		return rec, domain.NewError(domain.ErrClassParse, rec.ProductURL, fmt.Sprintf("product %s missing product_name", pid), nil)
	}
	return rec, nil
}

// ParseSizeChartForProduct parses Adidas JP size-chart API JSON:
//   - Always extracts "garment-measurement" (actual product-specific measurements: 胸囲, うしろ着丈, 袖丈, ウエスト, 股下, etc.).
//   - Extracts matching "size-guide" reference table (Tops for tops, Bottoms for bottoms) when available.
func ParseSizeChartForProduct(chartID, sizeCategory string, data []byte) ([]domain.SizeChartTable, error) {
	if !hasJSON(data) {
		return nil, nil
	}
	var sc sizeChartResponse
	if err := json.Unmarshal(data, &sc); err != nil {
		return nil, domain.NewError(domain.ErrClassParse, "", "decode size chart JSON", err)
	}
	wantCategory := ""
	catLower := strings.ToLower(strings.TrimSpace(sizeCategory))
	switch {
	case strings.Contains(chartID, "bottoms") || catLower == "bottoms" || catLower == "pants" || catLower == "shorts":
		wantCategory = "bottoms"
	case strings.Contains(chartID, "tops") || catLower == "tops" || catLower == "jackets" || catLower == "shirts":
		wantCategory = "tops"
	}

	var garmentTables, guideTables []domain.SizeChartTable
	for _, sec := range sc.Sections {
		switch sec.Name {
		case "garment-measurement":
			if tbl, ok := parseMatrixTable("garment-measurement", chartID, sec.Component.Title, sec.Component.Table); ok {
				garmentTables = append(garmentTables, tbl)
			}
		case "size-guide":
			for _, item := range sec.Component.Items {
				itLower := strings.ToLower(strings.TrimSpace(item.Title))
				if wantCategory != "" && itLower != "" && itLower != wantCategory {
					continue
				}
				if tbl, ok := parseMatrixTable("size-guide", chartID, item.Title, item.Table); ok {
					guideTables = append(guideTables, tbl)
				}
			}
		}
	}
	out := make([]domain.SizeChartTable, 0, len(garmentTables)+len(guideTables))
	out = append(out, garmentTables...)
	out = append(out, guideTables...)
	return out, nil
}

func parseMatrixTable(sourceType, chartID, title string, table [][]string) (domain.SizeChartTable, bool) {
	if len(table) < 2 {
		return domain.SizeChartTable{}, false
	}
	// Adidas JP table format is transposed:
	// row 0 = ["サイズ"/"ラベルサイズ", "J/2XS", "J/XS", ...]
	// row k = ["胸囲", "97cm", "101cm", ...]
	sizeHeader := table[0]
	if len(sizeHeader) < 2 {
		return domain.SizeChartTable{}, false
	}
	headers := make([]string, 0, len(table))
	for _, r := range table {
		if len(r) > 0 {
			headers = append(headers, strings.TrimSpace(r[0]))
		}
	}
	rows := make([]domain.SizeMeasurement, 0, len(sizeHeader)-1)
	for colIdx := 1; colIdx < len(sizeHeader); colIdx++ {
		label := strings.TrimSpace(sizeHeader[colIdx])
		if label == "" {
			continue
		}
		meas := make(map[string]string, len(table)-1)
		pairs := make([]string, 0, len(table)-1)
		for rowIdx := 1; rowIdx < len(table); rowIdx++ {
			metric := ""
			if len(table[rowIdx]) > 0 {
				metric = strings.TrimSpace(table[rowIdx][0])
			}
			val := ""
			if colIdx < len(table[rowIdx]) {
				val = strings.TrimSpace(table[rowIdx][colIdx])
			}
			if metric != "" {
				meas[metric] = val
				pairs = append(pairs, metric+": "+val)
			}
		}
		rows = append(rows, domain.SizeMeasurement{
			SequenceOrder: len(rows) + 1,
			LabelSize:     label,
			Measurements:  meas,
			OrderedPairs:  pairs,
		})
	}
	if len(rows) == 0 {
		return domain.SizeChartTable{}, false
	}
	secTitle := strings.TrimSpace(title)
	if secTitle == "" {
		secTitle = sourceType
	}
	return domain.SizeChartTable{
		SourceType:   sourceType,
		SectionTitle: secTitle,
		ChartID:      chartID,
		Headers:      headers,
		Rows:         rows,
	}, true
}

// ParseRecommendations extracts coordinated "Complete The Look" (rec_type == "ctl") products,
// accurately capturing both original and live SALE/discounted pricing.
func ParseRecommendations(baseURL string, data []byte) ([]domain.CoordinatedProduct, error) {
	var r recommendationsResponse
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, domain.NewError(domain.ErrClassParse, "", "decode recommendations JSON", err)
	}
	out := make([]domain.CoordinatedProduct, 0, 8)
	for _, p := range r.Embedded.Products {
		if !strings.EqualFold(p.RecType, "ctl") {
			continue
		}
		var origNoVat, saleNoVat int64
		orig := int64(math.Round(p.OriginalPrice))
		sale := int64(math.Round(p.DiscountPrice))
		for _, info := range p.Pricing.Info {
			typ := strings.ToUpper(strings.TrimSpace(info.Type))
			switch typ {
			case "ORIGINAL":
				if info.Value > 0 {
					orig = int64(math.Round(info.Value))
					origNoVat = int64(math.Round(info.ValueNoVat))
				}
			case "SALE", "CURRENT":
				if info.Value > 0 {
					sale = int64(math.Round(info.Value))
					saleNoVat = int64(math.Round(info.ValueNoVat))
				}
			}
		}
		if sale <= 0 {
			sale = orig
		}
		noVat := origNoVat
		if sale > 0 && sale < orig && saleNoVat > 0 {
			noVat = saleNoVat
		}
		cur := strings.TrimSpace(p.DisplayCurrency)
		if cur == "" {
			cur = "JPY"
		}
		out = append(out, domain.CoordinatedProduct{
			ProductID:        strings.TrimSpace(p.ProductID),
			ModelNumber:      strings.TrimSpace(p.ModelNumber),
			ProductName:      strings.TrimSpace(p.ProductName),
			Color:            strings.TrimSpace(p.Color),
			OriginalPriceJPY: orig,
			SalePriceJPY:     sale,
			PriceNoVatJPY:    noVat,
			Currency:         cur,
			ImageURL:         SanitizeMediaURL(p.Embedded.ThumbnailImage.Href),
			ProductURL:       CanonicalProductURL(baseURL, p.ProductURL),
			RecType:          p.RecType,
		})
	}
	return out, nil
}

// ParseReviewStats extracts aggregate ratings, recommendation rate, and sub-ratings
// for both apparel (Fit/Length/Comfort/Quality) and footwear (Size/Width/Comfort/Quality).
func ParseReviewStats(data []byte) (domain.ReviewSummary, error) {
	var rs reviewStatsResponse
	if err := json.Unmarshal(data, &rs); err != nil {
		return domain.ReviewSummary{}, domain.NewError(domain.ErrClassParse, "", "decode review stats JSON", err)
	}
	summary := domain.ReviewSummary{
		OverallRatingRange:  rs.OverallRatingRange,
		TotalReviewCount:    max(0, rs.TotalReviewCount),
		RecommendedCount:    max(0, rs.RecommendedCount),
		NotRecommendedCount: max(0, rs.NotRecommendedCount),
		HelpfulVoteCount:    max(0, rs.HelpfulVoteCount),
		NotHelpfulVoteCount: max(0, rs.NotHelpfulVoteCount),
	}
	if rs.AverageOverall > 0 {
		v := rs.AverageOverall
		summary.AverageRating = &v
	}
	recDenom := summary.RecommendedCount + summary.NotRecommendedCount
	if recDenom > 0 {
		pct := math.Round(float64(summary.RecommendedCount)/float64(recDenom)*1000) / 10
		summary.RecommendedRatePct = &pct
	}
	for _, ra := range rs.RatingsAverages {
		if ra.AverageRating <= 0 {
			continue
		}
		sv := &domain.SubRatingValue{
			ID:            strings.TrimSpace(ra.ID),
			Label:         strings.TrimSpace(ra.Label),
			AverageRating: ra.AverageRating,
			ValueRange:    ra.ValueRange,
			MinLabel:      strings.TrimSpace(ra.MinLabel),
			MidLabel:      strings.TrimSpace(ra.MidLabel),
			MaxLabel:      strings.TrimSpace(ra.MaxLabel),
		}
		idLower := strings.ToLower(strings.TrimSpace(ra.ID))
		switch {
		case idLower == "comfort" && (sv.Label == "幅" || strings.Contains(sv.MinLabel, "狭")):
			// adidas.jp's Japanese review-stats endpoint reuses id="Comfort" for the Width (幅) scale.
			summary.WidthRating = sv
		case idLower == "fit":
			summary.FitRating = sv
		case idLower == "size":
			summary.SizeRating = sv
		case idLower == "length":
			summary.LengthRating = sv
		case idLower == "width":
			summary.WidthRating = sv
		case idLower == "comfort":
			summary.ComfortRating = sv
		case idLower == "quality":
			summary.QualityRating = sv
		}
	}
	return summary, nil
}

// ParseReviews extracts individual user reviews and optional AI summary.
func ParseReviews(data []byte) ([]domain.UserReview, int, string, error) {
	var rr reviewsResponse
	if err := json.Unmarshal(data, &rr); err != nil {
		return nil, 0, "", domain.NewError(domain.ErrClassParse, "", "decode reviews JSON", err)
	}
	out := make([]domain.UserReview, 0, len(rr.Reviews))
	for _, r := range rr.Reviews {
		title := ""
		if r.Title != nil {
			title = strings.TrimSpace(*r.Title)
		}
		ur := domain.UserReview{
			ReviewID:        strings.TrimSpace(r.ID),
			ReviewerID:      strings.TrimSpace(r.UserNickname),
			Title:           title,
			Text:            strings.TrimSpace(r.Text),
			Rating:          r.Rating,
			RatingRange:     r.RatingRange,
			IsRecommended:   r.IsRecommended,
			FormattedDate:   strings.TrimSpace(r.FormattedDate),
			SubmissionTime:  strings.TrimSpace(r.SubmissionTime),
			Locale:          strings.TrimSpace(r.Locale),
			ReviewedColor:   strings.TrimSpace(r.Color),
			HelpfulCount:    max(0, r.PositiveCount),
			NotHelpfulCount: max(0, r.NegativeCount),
		}
		for _, q := range r.CustomQuestions {
			val := strings.TrimSpace(q.ValueLabel)
			if val == "" {
				val = strings.TrimSpace(q.Value)
			}
			label := q.DimensionLabel
			if label == "" {
				label = q.Label
			}
			ql := strings.ToLower(q.ID + " " + label)
			switch {
			case strings.Contains(ql, "fit") || strings.Contains(ql, "size") || strings.Contains(ql, "フィット") || strings.Contains(ql, "サイズ"):
				ur.FitRating = val
			case strings.Contains(ql, "length") || strings.Contains(ql, "丈") || strings.Contains(ql, "長"):
				ur.LengthRating = val
			case strings.Contains(ql, "quality") || strings.Contains(ql, "品質"):
				ur.QualityRating = val
			case strings.Contains(ql, "comfort") || strings.Contains(ql, "着心地") || strings.Contains(ql, "快適"):
				ur.ComfortRating = val
			}
		}
		out = append(out, ur)
	}
	aiSummary := ""
	if rr.ReviewSummaries != nil {
		aiSummary = strings.TrimSpace(rr.ReviewSummaries.Summary)
	}
	return out, max(0, rr.TotalResults), aiSummary, nil
}

func cleanSizes(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		t := strings.TrimSpace(s)
		if t == "" || strings.EqualFold(t, "hidden") {
			continue
		}
		out = append(out, t)
	}
	return out
}

func trimSlice(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" && t != "-" {
			out = append(out, t)
		}
	}
	return out
}

func stripRootBreadcrumb(crumbs []string) []string {
	out := make([]string, 0, len(crumbs))
	for _, c := range crumbs {
		if c == "トップ" || c == "Home" {
			continue
		}
		out = append(out, c)
	}
	return out
}

func extractFeatures(raw []json.RawMessage) []string {
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		var s string
		if err := json.Unmarshal(item, &s); err == nil {
			if t := strings.TrimSpace(s); t != "" {
				out = append(out, t)
			}
			continue
		}
		var obj struct {
			Texts []string `json:"texts"`
			Title string   `json:"title"`
			Text  string   `json:"text"`
		}
		if err := json.Unmarshal(item, &obj); err == nil {
			if len(obj.Texts) > 0 {
				parts := trimSlice(obj.Texts)
				if len(parts) >= 2 {
					out = append(out, parts[0]+": "+strings.Join(parts[1:], " / "))
				} else if len(parts) == 1 {
					out = append(out, parts[0])
				}
			} else if t := strings.TrimSpace(obj.Title); t != "" {
				if d := strings.TrimSpace(obj.Text); d != "" {
					out = append(out, t+" "+d)
				} else {
					out = append(out, t)
				}
			} else if d := strings.TrimSpace(obj.Text); d != "" {
				out = append(out, d)
			}
		}
	}
	return out
}

func extractHighlights(raw []json.RawMessage) []string {
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		var s string
		if err := json.Unmarshal(item, &s); err == nil {
			if t := strings.TrimSpace(s); t != "" {
				out = append(out, t)
			}
			continue
		}
		var obj struct {
			Title string `json:"title"`
			Text  string `json:"text"`
		}
		if err := json.Unmarshal(item, &obj); err == nil {
			title := strings.TrimSpace(obj.Title)
			text := strings.TrimSpace(obj.Text)
			switch {
			case title != "" && text != "":
				out = append(out, title+" "+text)
			case title != "":
				out = append(out, title)
			case text != "":
				out = append(out, text)
			}
		}
	}
	return out
}

// IsPetWear reports whether a product surfaced by adidas.jp's /men/ taxonomy endpoint is
// actually pet apparel (ペットウエア) rather than human men's/unisex clothing or footwear.
func IsPetWear(rec domain.ProductRecord) bool {
	if !strings.EqualFold(strings.TrimSpace(rec.Division), "accessories") {
		return false
	}
	for _, pt := range rec.ProductType {
		if strings.Contains(pt, "ペット") {
			return true
		}
	}
	return strings.Contains(rec.ProductName, "ペット")
}
