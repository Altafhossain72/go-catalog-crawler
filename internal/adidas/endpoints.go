package adidas

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var (
	validProductIDRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{3,20}$`)
	validModelNumberRe = regexp.MustCompile(`^[A-Za-z0-9_-]{2,24}$`)
	validSizeChartIDRe = regexp.MustCompile(`^size-chart-[A-Za-z0-9_-]{1,40}$`)
)

// SanitizeProductID validates product IDs to prevent path traversal or injection in URL construction.
func SanitizeProductID(id string) (string, error) {
	trimmed := strings.TrimSpace(id)
	if !validProductIDRe.MatchString(trimmed) {
		return "", fmt.Errorf("invalid product id %q", id)
	}
	return trimmed, nil
}

// SanitizeModelNumber validates model numbers (blocks ".." path-segment collapse).
func SanitizeModelNumber(model string) (string, error) {
	trimmed := strings.TrimSpace(model)
	if !validModelNumberRe.MatchString(trimmed) || strings.Contains(trimmed, "..") {
		return "", fmt.Errorf("invalid model number %q", model)
	}
	return trimmed, nil
}

// SanitizeSizeChartID validates Adidas size-chart IDs before URL interpolation.
func SanitizeSizeChartID(chartID string) (string, error) {
	trimmed := strings.TrimSpace(chartID)
	if !validSizeChartIDRe.MatchString(trimmed) || strings.Contains(trimmed, "..") {
		return "", fmt.Errorf("invalid size chart id %q", chartID)
	}
	return trimmed, nil
}

// TaxonomyURL builds the paginated men's catalog listing URL.
func TaxonomyURL(baseURL, query string, start int) string {
	return fmt.Sprintf("%s/api/search/tf/taxonomy?query=%s&start=%d",
		strings.TrimRight(baseURL, "/"),
		url.QueryEscape(query),
		max(0, start),
	)
}

// DetailURL builds the product detail JSON endpoint.
func DetailURL(baseURL, productID string) string {
	return fmt.Sprintf("%s/gw/prd/details/%s/detail", strings.TrimRight(baseURL, "/"), url.PathEscape(productID))
}

// AvailabilityURL builds the live size/stock availability endpoint.
func AvailabilityURL(baseURL, productID string) string {
	return fmt.Sprintf("%s/api/products/%s/availability", strings.TrimRight(baseURL, "/"), url.PathEscape(productID))
}

// SizeChartURL builds the size guide table endpoint for a resolved size_chart_id.
func SizeChartURL(baseURL, sizeChartID, productID string) string {
	return fmt.Sprintf("%s/size-chart/api/size-chart/%s?locale=ja_JP&productId=%s",
		strings.TrimRight(baseURL, "/"),
		url.PathEscape(sizeChartID),
		url.QueryEscape(productID),
	)
}

// RecommendationsURL builds the CTL (coordinated) + YMAL recommendations endpoint.
func RecommendationsURL(baseURL, productID string) string {
	return fmt.Sprintf("%s/gw/prd/recommendations/products/%s/ctl,ymal?product_limit_min=2&product_limit_max=52",
		strings.TrimRight(baseURL, "/"),
		url.PathEscape(productID),
	)
}

// ReviewStatsURL builds the aggregate rating & sub-rating endpoint.
func ReviewStatsURL(baseURL, productID, modelNumber string) string {
	return fmt.Sprintf("%s/gw/prd/reviews/%s/statistics/%s",
		strings.TrimRight(baseURL, "/"),
		url.PathEscape(productID),
		url.PathEscape(modelNumber),
	)
}

// ReviewsURL builds the paginated user reviews endpoint.
func ReviewsURL(baseURL, modelNumber string, limit, offset int, locale string) string {
	bvLocale := "ja_JP"
	include := "ja*"
	if strings.HasPrefix(strings.ToLower(locale), "en") {
		bvLocale = "en_US"
		include = "en*"
	}
	return fmt.Sprintf("%s/api/models/%s/reviews?limit=%d&offset=%d&sort=newest&ratings=&includeLocales=%s&bazaarVoiceLocale=%s",
		strings.TrimRight(baseURL, "/"),
		url.PathEscape(modelNumber),
		max(1, limit),
		max(0, offset),
		url.QueryEscape(include),
		url.QueryEscape(bvLocale),
	)
}

// CanonicalProductURL normalizes relative or tracking-polluted product URLs.
// Rejects non-HTTP(S) schemes (javascript:, file:, data:, etc.) and protocol-relative bypasses.
func CanonicalProductURL(baseURL, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "//") {
		return ""
	}
	base, err := url.Parse(strings.TrimRight(baseURL, "/") + "/")
	if err != nil {
		return ""
	}
	ref, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	resolved := base.ResolveReference(ref)
	if resolved.Scheme != "https" && resolved.Scheme != "http" {
		return ""
	}
	if resolved.Hostname() == "" || resolved.User != nil {
		return ""
	}
	resolved.RawQuery = ""
	resolved.Fragment = ""
	return resolved.String()
}

// SanitizeMediaURL allows only http/https image URLs with non-empty host.
func SanitizeMediaURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "//") {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
		return ""
	}
	return u.String()
}

// InferSizeChartID selects the appropriate Adidas JP size chart ID when SSR attribute_list
// is unavailable. Returns "" for footwear and accessories.
func InferSizeChartID(division, sizeCategory string, genericTypes []string, productName string) string {
	div := strings.ToLower(strings.TrimSpace(division))
	sc := strings.ToLower(strings.TrimSpace(sizeCategory))
	if div == "shoes" || div == "footwear" || div == "accessories" || sc == "shoes" || sc == "accessories" {
		return ""
	}
	if sc == "bottoms" || sc == "pants" || sc == "shorts" {
		return "size-chart-size-m_bottoms"
	}
	if sc == "tops" || sc == "jackets" || sc == "shirts" {
		return "size-chart-size-m_tops"
	}
	for _, gt := range genericTypes {
		g := strings.ToLower(gt)
		if strings.Contains(g, "pant") || strings.Contains(g, "short") || strings.Contains(g, "bottom") || strings.Contains(g, "tight") {
			return "size-chart-size-m_bottoms"
		}
		if strings.Contains(g, "top") || strings.Contains(g, "jacket") || strings.Contains(g, "shirt") || strings.Contains(g, "hoodie") || strings.Contains(g, "jersey") || strings.Contains(g, "sweat") {
			return "size-chart-size-m_tops"
		}
	}
	if strings.Contains(productName, "パンツ") || strings.Contains(productName, "ショーツ") || strings.Contains(productName, "タイツ") || strings.Contains(productName, "ボトム") {
		return "size-chart-size-m_bottoms"
	}
	if div == "clothing" || div == "apparel" {
		return "size-chart-size-m_tops"
	}
	return ""
}
