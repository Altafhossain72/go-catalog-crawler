package export

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Altafhossain72/go-catalog-crawler/internal/domain"
	"github.com/xuri/excelize/v2"
)

func TestSafeCellAndURLValidation(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"=SUM(1,2)", "'=SUM(1,2)"},
		{"  =CMD|'/C calc'!A0", "'  =CMD|'/C calc'!A0"},
		{"|calc", "'|calc"},
		{"+123", "'+123"},
		{"@SUM", "'@SUM"},
		{"hello\x00world", "helloworld"},
	}
	for _, tc := range cases {
		got, _ := safeCell(tc.in).(string)
		if got != tc.want {
			t.Fatalf("safeCell(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if !isSafeHTTPSURL("https://www.adidas.jp/" + strings.Repeat("a", 400)) {
		t.Fatalf("expected 422-char https URL to be accepted for native OOXML hyperlink")
	}
	if isSafeHTTPSURL("javascript:alert(1)") || isSafeHTTPSURL("http://example.com") {
		t.Fatalf("expected non-https URLs rejected")
	}
}

func TestWriteWorkbookEightSheetsStructureAndFormulas(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "test.xlsx")
	fit := 3.1
	jpRating := 4.4
	recPct := 95.4
	longURL := "https://www.adidas.jp/" + strings.Repeat("x", 320) + ".html"
	products := []domain.ProductRecord{
		{
			ProductID:         "T001",
			ProductName:       "Test Jacket =EVIL",
			ProductURL:        longURL,
			PrimaryImageURL:   "https://assets.adidas.com/images/t001.jpg",
			ImageURLs:         []string{"https://assets.adidas.com/images/t001.jpg"},
			Division:          "clothing",
			Category:          "オリジナルス",
			Gender:            "M",
			OriginalPriceJPY:  15000,
			SalePriceJPY:      12000,
			AvailabilityState: "IN_STOCK",
			DescriptionText:   "Full desc",
			SizeChartTables: []domain.SizeChartTable{
				{
					SourceType:   "garment-measurement",
					SectionTitle: "実寸サイズ",
					ChartID:      "size-chart-size-m_tops",
					Rows: []domain.SizeMeasurement{
						{
							SequenceOrder: 1,
							LabelSize:     "J/M",
							Measurements: map[string]string{
								"胸囲":    "110cm",
								"うしろ着丈": "70cm",
								"総袖丈":   "86cm",
								"袖口幅":   "21cm",
								"フード長さ": "53cm",
								"ウエスト":  "78cm",
							},
							OrderedPairs: []string{"胸囲: 110cm", "うしろ着丈: 70cm", "総袖丈: 86cm", "袖口幅: 21cm", "フード長さ: 53cm"},
						},
					},
				},
			},
			CoordinatedProducts: []domain.CoordinatedProduct{
				{ProductID: "C001", ProductName: "Pants", OriginalPriceJPY: 10000, SalePriceJPY: 8000, RecType: "ctl", ImageURL: "https://assets.adidas.com/images/c001.jpg", ProductURL: longURL},
			},
			ReviewSummary: domain.ReviewSummary{
				JapaneseAverageRating: &jpRating,
				JapaneseReviewCount:   40,
				AverageRating:         &fit,
				TotalReviewCount:      1,
				RecommendedRatePct:    &recPct,
				FitRating:             &domain.SubRatingValue{ID: "Fit", AverageRating: 3.1},
				WidthRating:           &domain.SubRatingValue{ID: "Comfort", Label: "幅", AverageRating: 4.1},
			},
		},
	}
	jobs := []domain.CrawlJob{{ProductID: "T001", Status: domain.StatusCompleted, Version: 2, Attempts: 1, UpdatedAt: time.Now().UTC()}}

	var pngBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{R: 30, G: 58, B: 138, A: 255})
		}
	}
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}

	if err := WriteWorkbook(products, Options{
		OutputPath: out, Mode: "replay", BaseURL: "https://www.adidas.jp",
		Metrics:    map[string]any{"completed": int64(1), "goroutines": 2},
		Jobs:       jobs,
		Thumbnails: map[string]Thumbnail{"T001": {Data: pngBuf.Bytes(), Ext: ".png"}},
	}); err != nil {
		t.Fatalf("WriteWorkbook failed: %v", err)
	}

	f, err := excelize.OpenFile(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	wantSheets := []string{sheetSummary, sheetFieldGuide, sheetProducts, sheetSizeChart, sheetImages, sheetCoordinated, sheetReviews, sheetAudit}
	if got := f.GetSheetList(); strings.Join(got, ",") != strings.Join(wantSheets, ",") {
		t.Fatalf("sheets = %v, want %v", got, wantSheets)
	}

	// Verify FullCalcOnLoad is enabled for Excel Protected View / recalc safety.
	calcProps, err := f.GetCalcProps()
	if err != nil || calcProps.FullCalcOnLoad == nil || !*calcProps.FullCalcOnLoad {
		t.Fatalf("expected FullCalcOnLoad=true, got %+v err=%v", calcProps, err)
	}
	// Verify native OOXML hyperlinks support >255-char URLs.
	hasLink, target, err := f.GetCellHyperLink(sheetProducts, "D3")
	if err != nil || !hasLink || target != longURL {
		t.Fatalf("expected native OOXML hyperlink on Products!D3 -> longURL, got has=%v target=%q err=%v", hasLink, target, err)
	}
	hasCTLLink, ctlTarget, err := f.GetCellHyperLink(sheetCoordinated, "M3")
	if err != nil || !hasCTLLink || ctlTarget != longURL {
		t.Fatalf("expected native OOXML hyperlink on CoordinatedProducts!M3, got has=%v target=%q err=%v", hasCTLLink, ctlTarget, err)
	}

	// Summary live KPI formulas (all 13 rows formula-driven & cached).
	for _, cell := range []string{"B7", "B8", "B9", "B10", "B11", "B12", "B13", "B14", "B15", "B16", "B17", "B18", "B19"} {
		formula, err := f.GetCellFormula(sheetSummary, cell)
		if err != nil || formula == "" {
			t.Fatalf("expected live formula in Summary!%s, got %q err=%v", cell, formula, err)
		}
	}
	// Summary nav uses native OOXML internal Location hyperlinks (no uncached HYPERLINK() formulas).
	for _, cell := range []string{"A4", "B4", "C4", "D4", "E4", "F4", "F5"} {
		has, target, err := f.GetCellHyperLink(sheetSummary, cell)
		if err != nil || !has || !strings.HasSuffix(target, "!A1") {
			t.Fatalf("expected internal Location hyperlink on Summary!%s, got has=%v target=%q err=%v", cell, has, target, err)
		}
		if fn, _ := f.GetCellFormula(sheetSummary, cell); fn != "" {
			t.Fatalf("expected no HYPERLINK() formula on Summary!%s, got %q", cell, fn)
		}
	}
	// Products live Sale %, Size Chart Rows, Garment Rows.
	saleF, _ := f.GetCellFormula(sheetProducts, "R3")
	if !strings.Contains(saleF, "IF(O3>0,(P3-O3)/O3,0)") {
		t.Fatalf("expected live Sale %% formula in Products!R3, got %q", saleF)
	}
	gmCountF, _ := f.GetCellFormula(sheetProducts, "AK3")
	if !strings.Contains(gmCountF, "COUNTIFS(SizeChart!") {
		t.Fatalf("expected live COUNTIFS Garment Rows formula in Products!AK3, got %q", gmCountF)
	}
	pics, err := f.GetPictures(sheetProducts, "AA3")
	if err != nil || len(pics) != 1 || pics[0].Extension != ".png" {
		t.Fatalf("expected 1 embedded png thumbnail in Products!AA3, got len=%d err=%v", len(pics), err)
	}
	if pics[0].Format == nil || !pics[0].Format.LockAspectRatio || pics[0].Format.Positioning != "twoCell" || pics[0].Format.Hyperlink != "https://assets.adidas.com/images/t001.jpg" {
		t.Fatalf("expected LockAspectRatio=true, Positioning=twoCell, and hyperlink, got %+v", pics[0].Format)
	}
	// SizeChart 12/12 normalized keys: Sleeve (J) empty when only 総袖丈 exists; Raglan/Total (K)=86cm; Cuff (L)=21cm; Hood (M)=53cm.
	slv, _ := f.GetCellValue(sheetSizeChart, "J3")
	raglan, _ := f.GetCellValue(sheetSizeChart, "K3")
	cuff, _ := f.GetCellValue(sheetSizeChart, "L3")
	hood, _ := f.GetCellValue(sheetSizeChart, "M3")
	if slv != "" || raglan != "86cm" || cuff != "21cm" || hood != "53cm" {
		t.Fatalf("unexpected SizeChart normalized sleeves/cuff/hood: sleeve=%q raglan=%q cuff=%q hood=%q", slv, raglan, cuff, hood)
	}
	// Reviews has 19 columns (A..S, incl. Reviewed Color, minus 4 dead per-review cols).
	revCols, _ := f.GetRows(sheetReviews)
	if len(revCols) < 2 || len(revCols[1]) != 19 {
		t.Fatalf("expected 19 columns on Reviews row 2, got %d", len(revCols[1]))
	}
	// Verify cached <v> formula values, ProductImages hyperlinks, and native boolean on Reviews!J.
	imgHasLink, _, err := f.GetCellHyperLink(sheetImages, "F3")
	if err != nil || !imgHasLink {
		t.Fatalf("expected native OOXML hyperlink on ProductImages!F3, got has=%v err=%v", imgHasLink, err)
	}
	sumB7, err := f.GetCellValue(sheetSummary, "B7")
	if err != nil || sumB7 != "1" {
		t.Fatalf("expected cached numeric value '1' in Summary!B7, got %q err=%v", sumB7, err)
	}
	prodAB3, err := f.GetCellValue(sheetProducts, "AB3")
	if err != nil || prodAB3 != "1" {
		t.Fatalf("expected cached numeric value '1' in Products!AB3, got %q err=%v", prodAB3, err)
	}
	jpRatCell, _ := f.GetCellValue(sheetProducts, "AN3")
	jpCntCell, _ := f.GetCellValue(sheetProducts, "AO3")
	glRatCell, _ := f.GetCellValue(sheetProducts, "AP3")
	widthCell, _ := f.GetCellValue(sheetProducts, "AX3")
	comfCell, _ := f.GetCellValue(sheetProducts, "AY3")
	if jpRatCell != "4.4" || jpCntCell != "40" || glRatCell != "3.1" || widthCell != "4.1" || comfCell != "" {
		t.Fatalf("unexpected JP/Global/Width review cells: AN3=%q AO3=%q AP3=%q AX3=%q AY3=%q", jpRatCell, jpCntCell, glRatCell, widthCell, comfCell)
	}
	revRecType, err := f.GetCellType(sheetReviews, "J3")
	if err == nil && revRecType != excelize.CellTypeBool && revRecType != excelize.CellTypeUnset {
		t.Fatalf("expected boolean or blank type on Reviews!J3, got %v", revRecType)
	}
	// Verify StreamWriter + native hyperlink reopen preserved Freeze Panes (YSplit=2), Tables, and landscape PageSetup.
	for _, sh := range []string{sheetProducts, sheetSizeChart, sheetImages, sheetCoordinated, sheetReviews, sheetAudit} {
		panes, err := f.GetPanes(sh)
		if err != nil || !panes.Freeze || panes.YSplit != 2 {
			t.Fatalf("expected frozen rows 1-2 on %s, got panes=%+v err=%v", sh, panes, err)
		}
		tables, err := f.GetTables(sh)
		if err != nil || len(tables) != 1 {
			t.Fatalf("expected 1 structured table on %s, got %d err=%v", sh, len(tables), err)
		}
		layout, err := f.GetPageLayout(sh)
		if err != nil || layout.Orientation == nil || *layout.Orientation != "landscape" {
			t.Fatalf("expected landscape page layout on %s, got %+v err=%v", sh, layout, err)
		}
	}
	// Verify long URL and product name cells wrap text so they never overflow neighboring columns.
	for _, tc := range []struct{ sheet, cell string }{
		{sheetProducts, "D3"},
		{sheetProducts, "Z3"},
		{sheetCoordinated, "L3"},
		{sheetCoordinated, "M3"},
		{sheetSizeChart, "B3"},
	} {
		sid, err := f.GetCellStyle(tc.sheet, tc.cell)
		if err != nil {
			t.Fatalf("GetCellStyle(%s!%s): %v", tc.sheet, tc.cell, err)
		}
		st, err := f.GetStyle(sid)
		if err != nil || st.Alignment == nil || !st.Alignment.WrapText {
			t.Fatalf("expected WrapText=true on %s!%s, got style=%+v err=%v", tc.sheet, tc.cell, st, err)
		}
	}
}

func TestFetchProductThumbnailsRespectsProductionCap(t *testing.T) {
	hosts := []string{"assets.adidas.com"}
	many := make([]domain.ProductRecord, MaxEmbedThumbnails+1)
	thumbs, failed, skipped := FetchProductThumbnails(t.Context(), many, 2, hosts)
	if !skipped || thumbs != nil || failed != 0 {
		t.Fatalf("expected skippedByCap=true above %d products, got thumbs=%v failed=%d skipped=%v",
			MaxEmbedThumbnails, thumbs, failed, skipped)
	}
	allow := buildHostAllowlist(hosts)
	if isAllowedImageURL("https://assets.adidas.com:8443/images/x.jpg", allow) {
		t.Fatalf("expected explicit non-443 port rejected")
	}
	if !isAllowedImageURL("https://assets.adidas.com/images/x.jpg", allow) {
		t.Fatalf("expected exact assets.adidas.com https URL allowed")
	}
}

func TestEmbeddedThumbnailIsStrictlySingleCellAndHiddenWhenAbsent(t *testing.T) {
	dir := t.TempDir()
	var pngBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{R: 15, G: 118, B: 110, A: 255})
		}
	}
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	prods := []domain.ProductRecord{{
		ProductID: "S001", ProductName: "Jacket", Division: "clothing",
		PrimaryImageURL: "https://assets.adidas.com/images/s001.jpg",
		ProductURL:      "https://www.adidas.jp/s001.html",
	}}
	// 1. Embedded mode: anchor must have from.row == to.row and from.col == to.col (sort/filter safe).
	withImg := filepath.Join(dir, "with_img.xlsx")
	if err := WriteWorkbook(prods, Options{
		OutputPath: withImg, Mode: "replay", BaseURL: "https://www.adidas.jp",
		Thumbnails: map[string]Thumbnail{"S001": {Data: pngBuf.Bytes(), Ext: ".png"}},
	}); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(withImg)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	foundDrawing := false
	reAnchor := regexp.MustCompile(`<xdr:from><xdr:col>(\d+)</xdr:col><xdr:colOff>\d+</xdr:colOff><xdr:row>(\d+)</xdr:row><xdr:rowOff>\d+</xdr:rowOff></xdr:from><xdr:to><xdr:col>(\d+)</xdr:col><xdr:colOff>\d+</xdr:colOff><xdr:row>(\d+)</xdr:row><xdr:rowOff>\d+</xdr:rowOff></xdr:to>`)
	for _, zf := range zr.File {
		if zf.Name == "xl/drawings/drawing1.xml" {
			foundDrawing = true
			rc, err := zf.Open()
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := io.ReadAll(rc)
			_ = rc.Close()
			m := reAnchor.FindStringSubmatch(string(raw))
			if m == nil || m[1] != m[3] || m[2] != m[4] {
				t.Fatalf("expected strictly single-cell twoCellAnchor, got XML=%s", string(raw))
			}
		}
	}
	if !foundDrawing {
		t.Fatalf("expected xl/drawings/drawing1.xml in embedded workbook")
	}

	// 2. URL-only mode: column AA must be hidden so no empty column appears.
	noImg := filepath.Join(dir, "no_img.xlsx")
	if err := WriteWorkbook(prods, Options{OutputPath: noImg, Mode: "replay", BaseURL: "https://www.adidas.jp"}); err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenFile(noImg)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	vis, err := f.GetColVisible(sheetProducts, "AA")
	if err != nil || vis {
		t.Fatalf("expected Products!AA hidden in URL-only mode, got visible=%v err=%v", vis, err)
	}
}

func TestPatchWorksheetFormulaValuesIgnoresSelfClosingCell(t *testing.T) {
	raw := []byte(`<row r="3"><c r="AA3" s="12"/><c r="AB3" s="14" t="str"><f>COUNTIF(A3:A5,A3)</f></c></row>`)
	out := string(patchWorksheetFormulaValues(raw, map[string]string{"AB3": "9"}))
	want := `<row r="3"><c r="AA3" s="12"/><c r="AB3" s="14"><f>COUNTIF(A3:A5,A3)</f><v>9</v></c></row>`
	if out != want {
		t.Fatalf("got  %s\nwant %s", out, want)
	}
}
