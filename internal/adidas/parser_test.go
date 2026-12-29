package adidas_test

import (
	"testing"

	"github.com/Altafhossain72/go-catalog-crawler/internal/adidas"
	"github.com/Altafhossain72/go-catalog-crawler/internal/domain"
)

func TestParseBundlePreservesSizeSequenceAndNormalizesSentinels(t *testing.T) {
	bundle := domain.RawBundle{
		ProductID:      "KZ1714",
		ModelNumber:    "RF477",
		SourceTaxonomy: "メンズ-ウェア・服",
		Breadcrumbs:    []string{"トップ", "メンズ", "ウェア・服"},
		TaxonomyItem: []byte(`{
			"productId":"KZ1714","modelId":"RF477","displayName":"トラックジャケット",
			"link":"/track/KZ1714.html?pr=rec&slot=1","price":30800,"salePrice":30800,
			"rating":4.37,"ratingCount":12,"availableSizes":["J/S","hidden","J/M"]
		}`),
		Detail: []byte(`{
			"product_id":"KZ1714","product_name":"リバプールFC トラックジャケット","model_number":"RF477",
			"product_url":"https://www.adidas.jp/track/KZ1714.html","color":"Cream White","total_colors":1,
			"category":"パフォーマンス","division":"clothing","size_category":"tops","display_currency":"JPY",
			"original_price":30800,"pricing":{"info":[{"value":30800,"value_no_vat":28000,"type":"ORIGINAL"}]},
			"product_types":["アウター","ジャージ"],"sport_ids":["Football"],"features":["CLIMACOOL"],
			"description":{"title":"Title","subtitle":"Sub","text":"Body text","bullets":["ルーズフィット"]},
			"_embedded":{"thumbnail_image":{"href":"https://assets.adidas.com/t.jpg"},"gallery_media":[]}
		}`),
		Availability: []byte(`{
			"id":"KZ1714","availability_status":"IN_STOCK",
			"variation_list":[{"sku":"1","size":"J/S","availability":3,"availability_status":"IN_STOCK"},{"sku":"2","size":"J/M","availability":0,"availability_status":"NOT_AVAILABLE"}]
		}`),
		SizeChartID: "size-chart-size-m_tops",
		SizeChart: []byte(`{
			"sections":[{"name":"size-guide","component":{"title":"メンズ参考サイズ","items":[
				{"title":"Tops","table":[
					["ラベルサイズ","J/2XS","J/XS","J/S","J/M"],
					["胸囲","77 - 80cm","81 - 84cm","85 - 88cm","89 - 92cm"],
					["ウェスト","63 - 66cm","67 - 70cm","71 - 74cm","75 - 78cm"]
				]}
			]}}]
		}`),
		Recommendations: []byte(`{
			"total":2,"_embedded":{"products":[
				{"product_id":"B75807","model_number":"BSZ08","product_name":"サンバ OG","product_url":"https://www.adidas.jp/samba/B75807.html","original_price":15950,"rec_type":"ctl","_embedded":{"thumbnail_image":{"href":"https://assets.adidas.com/s.jpg"}}},
				{"product_id":"IGNORE1","product_name":"YMAL item","rec_type":"ymal"}
			]}
		}`),
		ReviewStats: []byte(`{
			"total_review_count":676,"average_overall_rating":4.6,"recommended_count":634,"not_recommended_count":42,
			"ratings_averages":[
				{"id":"Fit","label":"フィット感","average_rating":3.1,"min_label":"タイト過ぎる","max_label":"緩すぎる"},
				{"id":"Length","label":"長さ","average_rating":3.2},
				{"id":"Comfort","label":"幅","average_rating":4.3},
				{"id":"Quality","label":"品質","average_rating":4.1}
			]
		}`),
		Reviews: []byte(`{
			"totalResults":1,"reviews":[
				{"id":"r1","userNickname":"swet","title":null,"formattedDate":"2024年2月13日","submissionTime":"2024-02-13T03:27:54Z","text":"最高です","isRecommended":true,"rating":5,"ratingRange":5,"locale":"ja_JP"}
			]
		}`),
	}

	rec, err := adidas.ParseBundle("https://www.adidas.jp", bundle)
	if err != nil {
		t.Fatalf("ParseBundle failed: %v", err)
	}
	if rec.PriceNoVatJPY != 28000 {
		t.Fatalf("expected ex-vat 28000, got %d", rec.PriceNoVatJPY)
	}
	if len(rec.AvailableSizes) != 1 || rec.AvailableSizes[0] != "J/S" {
		t.Fatalf("expected only in-stock J/S, got %v", rec.AvailableSizes)
	}
	if len(rec.SizeChartTables) != 1 || len(rec.SizeChartTables[0].Rows) != 4 {
		t.Fatalf("expected 4 ordered size rows, got %+v", rec.SizeChartTables)
	}
	if rec.SizeChartTables[0].Rows[0].SequenceOrder != 1 || rec.SizeChartTables[0].Rows[0].LabelSize != "J/2XS" {
		t.Fatalf("size order corrupted: %+v", rec.SizeChartTables[0].Rows[0])
	}
	if rec.SizeChartTables[0].Rows[3].Measurements["胸囲"] != "89 - 92cm" {
		t.Fatalf("chest measurement mismatch: %+v", rec.SizeChartTables[0].Rows[3])
	}
	if len(rec.CoordinatedProducts) != 1 || rec.CoordinatedProducts[0].ProductID != "B75807" {
		t.Fatalf("expected only CTL item B75807, got %+v", rec.CoordinatedProducts)
	}
	if rec.ReviewSummary.RecommendedRatePct == nil || *rec.ReviewSummary.RecommendedRatePct != 93.8 {
		t.Fatalf("expected 93.8%% recommended rate, got %v", rec.ReviewSummary.RecommendedRatePct)
	}
	// Upstream Japanese review stats reuse id="Comfort" for label="幅" (Width).
	if rec.ReviewSummary.WidthRating == nil || rec.ReviewSummary.WidthRating.AverageRating != 4.3 {
		t.Fatalf("expected WidthRating=4.3 from id=Comfort/label=幅, got %+v", rec.ReviewSummary.WidthRating)
	}
	if rec.ReviewSummary.ComfortRating != nil {
		t.Fatalf("expected ComfortRating=nil when upstream id=Comfort has label=幅, got %+v", rec.ReviewSummary.ComfortRating)
	}
	if rec.ReviewSummary.JapaneseAverageRating == nil || *rec.ReviewSummary.JapaneseAverageRating != 4.37 {
		t.Fatalf("expected JapaneseAverageRating=4.37 from taxonomy_item.rating, got %v", rec.ReviewSummary.JapaneseAverageRating)
	}
	if len(rec.Keywords) == 0 {
		t.Fatalf("expected non-empty synthesized keywords")
	}
}

func TestSanitizeProductIDBlocksTraversal(t *testing.T) {
	if _, err := adidas.SanitizeProductID("../etc/passwd"); err == nil {
		t.Fatalf("expected path traversal product id to be rejected")
	}
	if _, err := adidas.SanitizeProductID("HB9386"); err != nil {
		t.Fatalf("expected valid product id accepted: %v", err)
	}
	if _, err := adidas.SanitizeModelNumber(".."); err == nil {
		t.Fatalf("expected .. model number rejected")
	}
	if u := adidas.CanonicalProductURL("https://www.adidas.jp", "javascript:alert(1)"); u != "" {
		t.Fatalf("expected javascript URL rejected, got %q", u)
	}
	if u := adidas.CanonicalProductURL("https://www.adidas.jp", "//evil.com/x"); u != "" {
		t.Fatalf("expected protocol-relative URL rejected, got %q", u)
	}
}

func TestParseGarmentMeasurementNullMissingAndFootwearSubRatings(t *testing.T) {
	b := domain.RawBundle{
		ProductID:    "SH01",
		ModelNumber:  "MSH01",
		Detail:       []byte(`{"product_id":"SH01","product_name":"Runner","division":"shoes","size_category":"shoes","original_price":12000,"pricing":{"info":[{"value":9600,"value_no_vat":8727,"type":"SALE"},{"value":12000,"value_no_vat":10909,"type":"ORIGINAL"}]}}`),
		Availability: []byte(`{"id":"SH01","availability_status":"PREVIEW","variation_list":[{"sku":"1","size":"27.0cm","availability":5,"availability_status":"IN_STOCK"}]}`),
		SizeChart:    []byte(`null`),
		ReviewStats:  []byte(`{"total_review_count":10,"average_overall_rating":4.2,"ratings_averages":[{"id":"Size","label":"サイズ","average_rating":3.0,"min_label":"小さめ","max_label":"大きめ"},{"id":"Width","label":"幅","average_rating":2.8}]}`),
	}
	rec, err := adidas.ParseBundle("https://www.adidas.jp", b)
	if err != nil {
		t.Fatalf("ParseBundle err: %v", err)
	}
	if rec.SalePriceJPY != 9600 || rec.PriceNoVatJPY != 8727 {
		t.Fatalf("pricing order bug: sale=%d noVat=%d", rec.SalePriceJPY, rec.PriceNoVatJPY)
	}
	if len(rec.AvailableSizes) != 0 {
		t.Fatalf("PREVIEW product must not list available sizes, got %v", rec.AvailableSizes)
	}
	if len(rec.MissingSections) == 0 || rec.MissingSections[0] != "size_chart_not_applicable" {
		t.Fatalf("expected size_chart_not_applicable for JSON null, got %v", rec.MissingSections)
	}
	if rec.ReviewSummary.SizeRating == nil || rec.ReviewSummary.WidthRating == nil || rec.SenseOfSizeLabel == "" {
		t.Fatalf("expected footwear Size/Width ratings & SenseOfSize populated, got %+v %q", rec.ReviewSummary, rec.SenseOfSizeLabel)
	}

	sc := []byte(`{"sections":[
		{"name":"garment-measurement","component":{"title":"実寸サイズ","table":[["サイズ","J/S","J/M"],["胸囲","104cm","108cm"],["うしろ着丈","68cm","70cm"]]}},
		{"name":"size-guide","component":{"title":"メンズ参考サイズ","items":[
			{"title":"Tops","table":[["ラベルサイズ","J/S"],["胸囲","85-88cm"]]},
			{"title":"Bottoms","table":[["ラベルサイズ","J/S"],["ウエスト","71-74cm"]]}
		]}}
	]}`)
	tbls, err := adidas.ParseSizeChartForProduct("size-chart-size-m_tops", "tops", sc)
	if err != nil || len(tbls) != 2 {
		t.Fatalf("expected garment + filtered Tops table (2), got %d err=%v", len(tbls), err)
	}
	if tbls[0].SourceType != "garment-measurement" || tbls[0].Rows[1].Measurements["うしろ着丈"] != "70cm" {
		t.Fatalf("garment-measurement parsed incorrectly: %+v", tbls[0])
	}
	if tbls[1].SectionTitle != "Tops" {
		t.Fatalf("expected Bottoms filtered out for tops, got %+v", tbls[1])
	}
}

func TestIsPetWearFilter(t *testing.T) {
	if !adidas.IsPetWear(domain.ProductRecord{ProductID: "KY8729", Division: "accessories", ProductName: "ペット Tシャツ", ProductType: []string{"ペットウエア"}}) {
		t.Fatalf("expected KY8729 pet shirt filtered")
	}
	if adidas.IsPetWear(domain.ProductRecord{ProductID: "KE8167", Division: "clothing", ProductName: "MERCEDES-AMG PETRONAS F1チームDNAトラックトップ", ProductType: []string{"ジャージ"}}) {
		t.Fatalf("expected MEN'S PETRONAS F1 jacket NOT filtered")
	}
}

func TestParseBundleDeduplicatesImageTransformVariants(t *testing.T) {
	bundle := domain.RawBundle{
		ProductID: "JN1872",
		Detail: []byte(`{
			"product_id": "JN1872",
			"product_name": "Test Jacket",
			"_embedded": {
				"thumbnail_image": {"href": "https://assets.adidas.com/images/w_600,f_auto,q_auto/abc123/2026_JN1872_01.jpg"},
				"gallery_media": [
					{"type": "image", "large": {"href": "https://assets.adidas.com/images/w_1200,f_auto,q_auto/abc123/2026_JN1872_01.jpg"}},
					{"type": "image", "large": {"href": "https://assets.adidas.com/images/w_1200,f_auto,q_auto/def456/2026_JN1872_02.jpg"}}
				]
			}
		}`),
	}
	rec, err := adidas.ParseBundle("https://www.adidas.jp", bundle)
	if err != nil {
		t.Fatalf("ParseBundle: %v", err)
	}
	if len(rec.ImageURLs) != 2 {
		t.Fatalf("expected 2 deduplicated images, got %d: %v", len(rec.ImageURLs), rec.ImageURLs)
	}
	if rec.ImageURLs[0] != "https://assets.adidas.com/images/w_1200,f_auto,q_auto/abc123/2026_JN1872_01.jpg" {
		t.Fatalf("expected w_1200 upgrade in slot 0, got %s", rec.ImageURLs[0])
	}
	if rec.PrimaryImageURL != rec.ImageURLs[0] {
		t.Fatalf("expected PrimaryImageURL == ImageURLs[0] (%s), got %s", rec.ImageURLs[0], rec.PrimaryImageURL)
	}
}
