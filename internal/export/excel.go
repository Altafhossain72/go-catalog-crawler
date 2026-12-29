package export

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/Altafhossain72/go-catalog-crawler/internal/domain"
	"github.com/xuri/excelize/v2"
)

const (
	sheetSummary     = "Summary"
	sheetFieldGuide  = "FieldGuide"
	sheetProducts    = "Products"
	sheetSizeChart   = "SizeChart"
	sheetImages      = "ProductImages"
	sheetCoordinated = "CoordinatedProducts"
	sheetReviews     = "Reviews"
	sheetAudit       = "CrawlAudit"

	maxExcelCellChars    = 32700 // safe headroom under Excel's 32,767 UTF-16 limit
	maxOOXMLHyperlinkLen = 2079  // native OOXML <hyperlink> limit (vs 255 for =HYPERLINK())
)

// Options controls metadata and optional embedded thumbnails written into the workbook.
type Options struct {
	OutputPath string
	Mode       string
	BaseURL    string
	Metrics    map[string]any
	Jobs       []domain.CrawlJob
	Thumbnails map[string]Thumbnail // optional productID -> verified JPEG/PNG thumbnail for Products!AA
}

type colGroup struct {
	label string
	span  int
	color string // hex RGB without '#'
}

type styleBook struct {
	banner     int
	bannerSub  int
	sectionHdr int
	header     int
	navLink    int
	kpiLabel   int
	kpiInt     int
	kpiJPY     int
	kpiPct     int
	kpiText    int
	evenText   int
	oddText    int
	evenLink   int
	oddLink    int
	evenWrap   int
	oddWrap    int
	evenInt    int
	oddInt     int
	evenJPY    int
	oddJPY     int
	evenDec1   int
	oddDec1    int
	evenPct1   int
	oddPct1    int
	evenCenter int
	oddCenter  int
	badgeGreen int
	badgeAmber int
	badgeRed   int
	noteText   int
	groupFill  map[string]int
}

func buildStyles(f *excelize.File) (styleBook, error) {
	var sb styleBook
	sb.groupFill = make(map[string]int)
	var err error
	thinBorder := []excelize.Border{
		{Type: "bottom", Color: "E2E8F0", Style: 1},
	}
	boxBorder := []excelize.Border{
		{Type: "top", Color: "CBD5E1", Style: 1},
		{Type: "bottom", Color: "CBD5E1", Style: 1},
		{Type: "left", Color: "CBD5E1", Style: 1},
		{Type: "right", Color: "CBD5E1", Style: 1},
	}
	mk := func(s *excelize.Style) (int, error) {
		if err != nil {
			return 0, err
		}
		id, e := f.NewStyle(s)
		if e != nil {
			err = e
		}
		return id, err
	}

	fontFamily := "Calibri"
	evenFill := excelize.Fill{Type: "pattern", Color: []string{"FFFFFF"}, Pattern: 1}
	oddFill := excelize.Fill{Type: "pattern", Color: []string{"F8FAFC"}, Pattern: 1}

	sb.banner, _ = mk(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF", Size: 16, Family: fontFamily},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"0F172A"}, Pattern: 1},
		Alignment: &excelize.Alignment{Vertical: "center", Horizontal: "left", Indent: 1},
	})
	sb.bannerSub, _ = mk(&excelize.Style{
		Font:      &excelize.Font{Italic: true, Color: "CBD5E1", Size: 10, Family: fontFamily},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"1E293B"}, Pattern: 1},
		Alignment: &excelize.Alignment{Vertical: "center", Horizontal: "left", Indent: 1},
	})
	sb.sectionHdr, _ = mk(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF", Size: 10, Family: fontFamily},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"334155"}, Pattern: 1},
		Alignment: &excelize.Alignment{Vertical: "center", Horizontal: "left", Indent: 1},
		Border:    boxBorder,
	})
	sb.header, _ = mk(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF", Size: 10, Family: fontFamily},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"0F172A"}, Pattern: 1},
		Alignment: &excelize.Alignment{Vertical: "center", Horizontal: "left", WrapText: true},
		Border: []excelize.Border{
			{Type: "bottom", Color: "2563EB", Style: 2},
			{Type: "right", Color: "334155", Style: 1},
		},
	})
	sb.navLink, _ = mk(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "1D4ED8", Underline: "single", Size: 10, Family: fontFamily},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"EFF6FF"}, Pattern: 1},
		Alignment: &excelize.Alignment{Vertical: "center", Horizontal: "center"},
		Border:    boxBorder,
	})
	sb.kpiLabel, _ = mk(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "1E293B", Size: 10, Family: fontFamily},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"F1F5F9"}, Pattern: 1},
		Alignment: &excelize.Alignment{Vertical: "center", Horizontal: "left", Indent: 1},
		Border:    boxBorder,
	})
	sb.kpiInt, _ = mk(&excelize.Style{
		Font:         &excelize.Font{Bold: true, Color: "0F172A", Size: 11, Family: fontFamily},
		Fill:         evenFill,
		Alignment:    &excelize.Alignment{Vertical: "center", Horizontal: "right"},
		Border:       boxBorder,
		CustomNumFmt: strPtr("#,##0"),
	})
	sb.kpiJPY, _ = mk(&excelize.Style{
		Font:         &excelize.Font{Bold: true, Color: "0F172A", Size: 11, Family: fontFamily},
		Fill:         evenFill,
		Alignment:    &excelize.Alignment{Vertical: "center", Horizontal: "right"},
		Border:       boxBorder,
		CustomNumFmt: strPtr("¥#,##0"),
	})
	sb.kpiPct, _ = mk(&excelize.Style{
		Font:         &excelize.Font{Bold: true, Color: "0F172A", Size: 10, Family: fontFamily},
		Fill:         evenFill,
		Alignment:    &excelize.Alignment{Vertical: "center", Horizontal: "right"},
		Border:       boxBorder,
		CustomNumFmt: strPtr("0.0%"),
	})
	sb.kpiText, _ = mk(&excelize.Style{
		Font:      &excelize.Font{Color: "334155", Size: 10, Family: fontFamily},
		Fill:      evenFill,
		Alignment: &excelize.Alignment{Vertical: "center", Horizontal: "left", Indent: 1, WrapText: true},
		Border:    boxBorder,
	})
	sb.noteText, _ = mk(&excelize.Style{
		Font:      &excelize.Font{Color: "334155", Size: 9, Family: fontFamily},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"F8FAFC"}, Pattern: 1},
		Alignment: &excelize.Alignment{Vertical: "center", Horizontal: "left", Indent: 1, WrapText: true},
		Border:    thinBorder,
	})

	rowStyle := func(fill excelize.Fill, align *excelize.Alignment, numFmt string, font *excelize.Font) (int, error) {
		if font == nil {
			font = &excelize.Font{Color: "0F172A", Size: 10, Family: fontFamily}
		}
		s := &excelize.Style{
			Font:      font,
			Fill:      fill,
			Alignment: align,
			Border:    thinBorder,
		}
		if numFmt != "" {
			s.CustomNumFmt = strPtr(numFmt)
		}
		return mk(s)
	}
	leftTop := &excelize.Alignment{Vertical: "top", Horizontal: "left"}
	leftWrap := &excelize.Alignment{Vertical: "top", Horizontal: "left", WrapText: true}
	rightTop := &excelize.Alignment{Vertical: "top", Horizontal: "right"}
	centerTop := &excelize.Alignment{Vertical: "top", Horizontal: "center"}
	linkFont := &excelize.Font{Color: "1D4ED8", Underline: "single", Size: 9, Family: fontFamily}

	sb.evenText, _ = rowStyle(evenFill, leftTop, "", nil)
	sb.oddText, _ = rowStyle(oddFill, leftTop, "", nil)
	sb.evenLink, _ = rowStyle(evenFill, leftWrap, "", linkFont)
	sb.oddLink, _ = rowStyle(oddFill, leftWrap, "", linkFont)
	sb.evenWrap, _ = rowStyle(evenFill, leftWrap, "", nil)
	sb.oddWrap, _ = rowStyle(oddFill, leftWrap, "", nil)
	sb.evenInt, _ = rowStyle(evenFill, rightTop, "#,##0", nil)
	sb.oddInt, _ = rowStyle(oddFill, rightTop, "#,##0", nil)
	sb.evenJPY, _ = rowStyle(evenFill, rightTop, "¥#,##0", nil)
	sb.oddJPY, _ = rowStyle(oddFill, rightTop, "¥#,##0", nil)
	sb.evenDec1, _ = rowStyle(evenFill, rightTop, "0.0", nil)
	sb.oddDec1, _ = rowStyle(oddFill, rightTop, "0.0", nil)
	// True Excel percentage format (cells store decimals like 0.954, -0.20 so formulas/averages work cleanly).
	sb.evenPct1, _ = rowStyle(evenFill, rightTop, "0.0%", nil)
	sb.oddPct1, _ = rowStyle(oddFill, rightTop, "0.0%", nil)
	sb.evenCenter, _ = rowStyle(evenFill, centerTop, "", nil)
	sb.oddCenter, _ = rowStyle(oddFill, centerTop, "", nil)

	badge := func(bg, fg string) (int, error) {
		return mk(&excelize.Style{
			Font:      &excelize.Font{Bold: true, Color: fg, Size: 9, Family: fontFamily},
			Fill:      excelize.Fill{Type: "pattern", Color: []string{bg}, Pattern: 1},
			Alignment: &excelize.Alignment{Vertical: "center", Horizontal: "center"},
			Border:    thinBorder,
		})
	}
	sb.badgeGreen, _ = badge("DCFCE7", "166534")
	sb.badgeAmber, _ = badge("FEF3C7", "92400E")
	sb.badgeRed, _ = badge("FEE2E2", "991B1B")

	for _, hex := range []string{"1E3A8A", "065F46", "0F766E", "115E59", "4338CA", "334155", "6D28D9", "0369A1", "B45309", "475569"} {
		id, _ := mk(&excelize.Style{
			Font:      &excelize.Font{Bold: true, Color: "FFFFFF", Size: 9, Family: fontFamily},
			Fill:      excelize.Fill{Type: "pattern", Color: []string{hex}, Pattern: 1},
			Alignment: &excelize.Alignment{Vertical: "center", Horizontal: "center"},
			Border: []excelize.Border{
				{Type: "left", Color: "FFFFFF", Style: 2},
				{Type: "right", Color: "FFFFFF", Style: 2},
				{Type: "bottom", Color: "FFFFFF", Style: 1},
			},
		})
		sb.groupFill[hex] = id
	}
	return sb, err
}

func divisionRank(div string) int {
	switch strings.ToLower(strings.TrimSpace(div)) {
	case "clothing":
		return 0
	case "shoes":
		return 1
	case "accessories":
		return 2
	default:
		return 3
	}
}

// WriteWorkbook exports a presentation-grade, requirement-organized 8-sheet Excel workbook
// designed directly around the catalog specification:
//   - Summary: executive dashboard with live formulas (+ cached <v>), navigation links & methodology notes
//   - FieldGuide: Spec p.1–6 requirement-to-column mapping & live fill-rate coverage
//   - Products: 1 row/product in spec reading order with Row-1 section bands & live cross-sheet COUNTIFs
//   - SizeChart: 1NF ordered row-per-size table (garment-measurement first, Sequence #1..N)
//   - ProductImages: 1NF gallery images (1 row/image, every URL clickable via native OOXML hyperlink)
//   - CoordinatedProducts: Complete The Look pairings with live Discount % formula & hyperlinks
//   - Reviews: 19 high-signal columns (native booleans on Recommended, empty per-review slots removed)
//   - CrawlAudit: durable WAL state-machine verification log
func WriteWorkbook(products []domain.ProductRecord, opts Options) error {
	dir := filepath.Dir(opts.OutputPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}

	// Sort apparel (rich per-product garment measurements) first, then shoes, then accessories.
	sorted := make([]domain.ProductRecord, len(products))
	copy(sorted, products)
	sort.Slice(sorted, func(i, j int) bool {
		ri, rj := divisionRank(sorted[i].Division), divisionRank(sorted[j].Division)
		if ri != rj {
			return ri < rj
		}
		return sorted[i].ProductID < sorted[j].ProductID
	})

	f := excelize.NewFile()
	fClosed := false
	defer func() {
		if !fClosed {
			_ = f.Close()
		}
	}()

	if err := f.SetSheetName("Sheet1", sheetSummary); err != nil {
		return err
	}
	tabColors := map[string]string{
		sheetSummary:     "0F172A",
		sheetFieldGuide:  "0284C7",
		sheetProducts:    "1D4ED8",
		sheetSizeChart:   "0F766E",
		sheetImages:      "4338CA",
		sheetCoordinated: "7C3AED",
		sheetReviews:     "B45309",
		sheetAudit:       "475569",
	}
	orderedSheets := []string{
		sheetSummary, sheetFieldGuide, sheetProducts, sheetSizeChart,
		sheetImages, sheetCoordinated, sheetReviews, sheetAudit,
	}
	for _, name := range orderedSheets[1:] {
		if _, err := f.NewSheet(name); err != nil {
			return err
		}
	}
	for name, hex := range tabColors {
		color := hex
		if err := f.SetSheetProps(name, &excelize.SheetPropsOptions{TabColorRGB: &color}); err != nil {
			return err
		}
	}

	sb, err := buildStyles(f)
	if err != nil {
		return fmt.Errorf("create styles: %w", err)
	}

	for _, name := range orderedSheets {
		fitH := 0
		if name == sheetSummary || name == sheetFieldGuide {
			fitH = 1 // Keep executive & guide sheets on one crisp landscape page each.
		}
		// Must run BEFORE NewStreamWriter so StreamWriter.Flush() preserves pageSetup & fitToPage.
		if err := configurePrintLayout(f, name, fitH); err != nil {
			return fmt.Errorf("print setup %s: %w", name, err)
		}
	}

	fc := newFormulaCache()
	nProducts := len(sorted)
	nSizeRows, nGarmentRows, err := writeSizeChartSheet(f, sorted, sb)
	if err != nil {
		return fmt.Errorf("write size chart: %w", err)
	}
	nImageRows, err := writeProductImagesSheet(f, sorted, sb)
	if err != nil {
		return fmt.Errorf("write product images: %w", err)
	}
	nCTLRows, err := writeCoordinatedSheet(f, sorted, sb, fc)
	if err != nil {
		return fmt.Errorf("write coordinated: %w", err)
	}
	nReviewRows, uniqueReviews, err := writeReviewsSheet(f, sorted, sb)
	if err != nil {
		return fmt.Errorf("write reviews: %w", err)
	}
	nAuditRows, err := writeAuditSheet(f, opts.Jobs, sb)
	if err != nil {
		return fmt.Errorf("write audit: %w", err)
	}
	counts := summaryCounts{
		products:      nProducts,
		sizeRows:      nSizeRows,
		garmentRows:   nGarmentRows,
		imageRows:     nImageRows,
		ctlRows:       nCTLRows,
		reviewRows:    nReviewRows,
		uniqueReviews: uniqueReviews,
		auditRows:     nAuditRows,
	}
	if err := writeProductsSheet(f, sorted, sb, counts, len(opts.Thumbnails) > 0, fc); err != nil {
		return fmt.Errorf("write products: %w", err)
	}
	if err := writeFieldGuideSheet(f, sorted, sb, counts); err != nil {
		return fmt.Errorf("write field guide: %w", err)
	}
	if err := writeSummarySheet(f, sorted, opts, sb, counts, fc); err != nil {
		return fmt.Errorf("write summary: %w", err)
	}

	if err := f.SetCalcProps(&excelize.CalcPropsOptions{FullCalcOnLoad: boolPtr(true)}); err != nil {
		return fmt.Errorf("set calc props: %w", err)
	}

	idx, err := f.GetSheetIndex(sheetSummary)
	if err != nil {
		return err
	}
	f.SetActiveSheet(idx)

	tmpFile, err := os.CreateTemp(dir, ".tmp-workbook-*.xlsx")
	if err != nil {
		return fmt.Errorf("create temp workbook: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := f.WriteTo(tmpFile); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp workbook: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("fsync temp workbook: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp workbook: %w", err)
	}
	fClosed = true
	_ = f.Close()

	// Attach native OOXML <hyperlink> elements and optional auto-fit embedded thumbnails after
	// StreamWriter Flush (hyperlinks support up to 2,079 chars, work in Protected View without
	// formula recalc, and never trigger #VALUE!).
	if err := attachNativeHyperlinksAndImages(tmpPath, sorted, opts.Thumbnails); err != nil {
		return fmt.Errorf("attach hyperlinks/images: %w", err)
	}
	if err := injectCachedFormulaValues(tmpPath, fc); err != nil {
		return fmt.Errorf("inject cached formula values: %w", err)
	}

	// Deliverable workbook is user-shareable (email attachment); WAL/DLQ stay strictly 0600.
	if err := os.Chmod(tmpPath, 0o644); err != nil {
		return fmt.Errorf("chmod temp workbook: %w", err)
	}
	if err := os.Rename(tmpPath, opts.OutputPath); err != nil {
		return fmt.Errorf("rename workbook: %w", err)
	}
	cleanupTmp = false
	if df, err := os.Open(dir); err == nil {
		_ = df.Sync()
		_ = df.Close()
	}
	return nil
}

// attachNativeHyperlinksAndImages reopens the flushed workbook to attach native OOXML external
// hyperlinks on Products (D=PDP, Z=Primary Image), ProductImages (F=Image, G=PDP), and
// CoordinatedProducts (L=Image, M=PDP), plus optional single-cell thumbnails on Products (AA=Image Preview).
func attachNativeHyperlinksAndImages(path string, products []domain.ProductRecord, thumbs map[string]Thumbnail) error {
	f, err := excelize.OpenFile(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	ctlRow := 3
	imgRow := 3
	for i, p := range products {
		pRow := i + 3
		if isSafeHTTPSURL(p.ProductURL) {
			if err := f.SetCellHyperLink(sheetProducts, fmt.Sprintf("D%d", pRow), p.ProductURL, "External"); err != nil {
				return err
			}
		}
		if isSafeHTTPSURL(p.PrimaryImageURL) {
			if err := f.SetCellHyperLink(sheetProducts, fmt.Sprintf("Z%d", pRow), p.PrimaryImageURL, "External"); err != nil {
				return err
			}
		}
		for _, imgURL := range p.ImageURLs {
			if isSafeHTTPSURL(imgURL) {
				if err := f.SetCellHyperLink(sheetImages, fmt.Sprintf("F%d", imgRow), imgURL, "External"); err != nil {
					return err
				}
			}
			if isSafeHTTPSURL(p.ProductURL) {
				if err := f.SetCellHyperLink(sheetImages, fmt.Sprintf("G%d", imgRow), p.ProductURL, "External"); err != nil {
					return err
				}
			}
			imgRow++
		}
		if thumb, ok := thumbs[p.ProductID]; ok && len(thumb.Data) > 0 && thumb.Ext != "" {
			// ScaleX/ScaleY=0.90 with OffsetX=25, OffsetY=4 inside col AA (width 15 = 120px) and
			// row height 66pt (~78px in excelize) yields a 70x70px thumbnail strictly inside one
			// cell (from.row == to.row, from.col == to.col) so Excel Sort & Filter never detaches it.
			picFmt := &excelize.GraphicOptions{
				AutoFit:         true,
				LockAspectRatio: true,
				Positioning:     "twoCell",
				ScaleX:          0.90,
				ScaleY:          0.90,
				OffsetX:         25,
				OffsetY:         4,
			}
			if isSafeHTTPSURL(p.PrimaryImageURL) {
				picFmt.Hyperlink = p.PrimaryImageURL
				picFmt.HyperlinkType = "External"
			}
			if err := f.AddPictureFromBytes(sheetProducts, fmt.Sprintf("AA%d", pRow), &excelize.Picture{
				Extension: thumb.Ext,
				File:      thumb.Data,
				Format:    picFmt,
			}); err != nil {
				return fmt.Errorf("embed thumbnail for %s: %w", p.ProductID, err)
			}
		}
		for _, c := range p.CoordinatedProducts {
			if isSafeHTTPSURL(c.ImageURL) {
				if err := f.SetCellHyperLink(sheetCoordinated, fmt.Sprintf("L%d", ctlRow), c.ImageURL, "External"); err != nil {
					return err
				}
			}
			if isSafeHTTPSURL(c.ProductURL) {
				if err := f.SetCellHyperLink(sheetCoordinated, fmt.Sprintf("M%d", ctlRow), c.ProductURL, "External"); err != nil {
					return err
				}
			}
			ctlRow++
		}
	}
	if len(thumbs) == 0 {
		// Hide empty Image Preview column in URL-only mode without shifting Summary formula refs.
		if err := f.SetColVisible(sheetProducts, "AA", false); err != nil {
			return err
		}
	}
	if err := f.SetCalcProps(&excelize.CalcPropsOptions{FullCalcOnLoad: boolPtr(true)}); err != nil {
		return err
	}
	return f.Save()
}

func isSafeHTTPSURL(raw string) bool {
	u := strings.TrimSpace(raw)
	return strings.HasPrefix(u, "https://") && len(u) <= maxOOXMLHyperlinkLen && !strings.ContainsAny(u, "\r\n\t\"")
}

type summaryCounts struct {
	products      int
	sizeRows      int
	garmentRows   int
	imageRows     int
	ctlRows       int
	reviewRows    int
	uniqueReviews int
	auditRows     int
}

func writeSummarySheet(f *excelize.File, products []domain.ProductRecord, opts Options, sb styleBook, c summaryCounts, fc formulaCache) error {
	showGrid := false
	if err := f.SetSheetView(sheetSummary, 0, &excelize.ViewOptions{ShowGridLines: &showGrid}); err != nil {
		return err
	}
	colWidths := map[string]float64{"A": 44, "B": 18, "C": 14, "D": 18, "E": 18, "F": 36}
	for col, w := range colWidths {
		if err := f.SetColWidth(sheetSummary, col, col, w); err != nil {
			return err
		}
	}

	// Title Banner (A1:F1 / A2:F2)
	_ = f.SetRowHeight(sheetSummary, 1, 34)
	_ = f.SetRowHeight(sheetSummary, 2, 20)
	_ = f.MergeCell(sheetSummary, "A1", "F1")
	_ = f.MergeCell(sheetSummary, "A2", "F2")
	_ = f.SetCellValue(sheetSummary, "A1", "adidas Japan Men's Product Catalog — Normalized Deliverable")
	_ = f.SetCellStyle(sheetSummary, "A1", "F1", sb.banner)
	subTitle := fmt.Sprintf("Generated %s  |  Source: %s  |  Mode: %s  |  Target: 200-300 men's products  |  8 Organized Tabs",
		time.Now().UTC().Format("2006-01-02 15:04 UTC"), opts.BaseURL, opts.Mode)
	_ = f.SetCellValue(sheetSummary, "A2", subTitle)
	_ = f.SetCellStyle(sheetSummary, "A2", "F2", sb.bannerSub)

	// Quick Navigation Bar (Rows 4–5)
	_ = f.SetRowHeight(sheetSummary, 4, 24)
	navItems := []struct {
		cell  string
		sheet string
		label string
	}{
		{"A4", sheetFieldGuide, "Field Guide →"},
		{"B4", sheetProducts, "Products →"},
		{"C4", sheetSizeChart, "SizeChart →"},
		{"D4", sheetImages, "ProductImages →"},
		{"E4", sheetCoordinated, "Coordinated (CTL) →"},
		{"F4", sheetReviews, "Reviews →"},
		{"F5", sheetAudit, "CrawlAudit (WAL) →"},
	}
	for _, n := range navItems {
		_ = f.SetCellValue(sheetSummary, n.cell, n.label)
		_ = f.SetCellHyperLink(sheetSummary, n.cell, "'"+n.sheet+"'!A1", "Location")
		_ = f.SetCellStyle(sheetSummary, n.cell, n.cell, sb.navLink)
	}
	_ = f.SetRowHeight(sheetSummary, 5, 18)
	_ = f.MergeCell(sheetSummary, "A5", "E5")
	_ = f.SetCellValue(sheetSummary, "A5", "DB / pandas / DuckDB note: all 6 data sheets define Row-2 OOXML Tables (tbl*); pass header=1 / skiprows=1. Formulas include cached numeric <v> values.")
	_ = f.SetCellStyle(sheetSummary, "A5", "E5", sb.noteText)

	divCounts := make(map[string]int)
	catCounts := make(map[string]int)
	genderCounts := make(map[string]int)
	var withGarment, withSense, jaProds, enProds, jaRows, enRows int
	for _, p := range products {
		div := p.Division
		if div == "" {
			div = "(unspecified)"
		}
		divCounts[div]++
		cat := p.Category
		if cat == "" {
			cat = "(unspecified)"
		}
		catCounts[cat]++
		g := strings.TrimSpace(p.Gender)
		if g == "" {
			g = "(unspecified)"
		}
		genderCounts[g]++
		for _, t := range p.SizeChartTables {
			if t.SourceType == "garment-measurement" {
				withGarment++
				break
			}
		}
		if len(p.Reviews) > 0 {
			isJA := false
			for _, rv := range p.Reviews {
				if strings.HasPrefix(strings.ToLower(rv.Locale), "ja") {
					isJA = true
					jaRows++
				} else {
					enRows++
				}
			}
			if isJA {
				jaProds++
			} else {
				enProds++
			}
		}
		if p.SenseOfSizeLabel != "" {
			withSense++
		}
	}

	// Data starts at Row 3 on all 6 data sheets (Row 1 = group banner, Row 2 = Table header).
	// Products column layout (56 cols A..BD):
	//   A=ProductID, F=Category, G=Division, J=Gender, O=OriginalPrice, S=AvailabilityStatus,
	//   AA=ImagePreview, AF=GeneralDescription, AJ=SizeChartRows, AK=GarmentRows, AL=CTLCount, AM=ReviewRows,
	//   AN=JPRating, AO=JPReviews, AP=GlobalRating, AQ=GlobalTotalReviews
	pLast := max(3, c.products+2)
	sLast := max(3, c.sizeRows+2)
	imgLast := max(3, c.imageRows+2)
	ctlLast := max(3, c.ctlRows+2)
	rLast := max(3, c.reviewRows+2)
	aLast := max(3, c.auditRows+2)

	row := 6
	if err := writeSummaryWideHdr(f, row, "Executive KPIs (Live Excel Formulas)", "Value", "Share", "Notes", sb.sectionHdr); err != nil {
		return err
	}
	kpiStart := row + 1
	row++

	type kpiRow struct {
		label     string
		formula   string
		val       any
		cachedNum float64
		valStyl   int
		share     string
		shareNum  *float64
		notes     string
	}
	var nInStock, nWithSC, nWithStats, nWithRev, nWithDesc, nAuditDone int
	var sumPrice float64
	for _, p := range products {
		if p.AvailabilityState == "IN_STOCK" {
			nInStock++
		}
		sumPrice += float64(p.OriginalPriceJPY)
		if len(p.SizeChartTables) > 0 {
			nWithSC++
		}
		if p.ReviewSummary.TotalReviewCount > 0 {
			nWithStats++
		}
		if len(p.Reviews) > 0 {
			nWithRev++
		}
		if p.DescriptionText != "" {
			nWithDesc++
		}
	}
	for _, j := range opts.Jobs {
		if j.Status == domain.StatusCompleted {
			nAuditDone++
		}
	}
	avgPrice := 0.0
	if len(products) > 0 {
		avgPrice = sumPrice / float64(len(products))
	}
	ratio := func(num, den int) *float64 {
		v := 0.0
		if den > 0 {
			v = float64(num) / float64(den)
		}
		return &v
	}
	kpis := []kpiRow{
		{"Total Unique Products", fmt.Sprintf("=COUNTA(%s!A3:A%d)", sheetProducts, pLast), nil, float64(c.products), sb.kpiInt, "1.0", nil, "Target brief: 200-300 men's products (clothing -> shoes; pet-wear excluded)"},
		{"In-Stock Products", fmt.Sprintf(`=COUNTIF(%s!S3:S%d,"IN_STOCK")`, sheetProducts, pLast), nil, float64(nInStock), sb.kpiInt, fmt.Sprintf("=B%d/$B$%d", row+1, kpiStart), ratio(nInStock, c.products), "Excludes PREVIEW & NOT_AVAILABLE"},
		{"Average Original Price (JPY)", fmt.Sprintf("=AVERAGE(%s!O3:O%d)", sheetProducts, pLast), nil, avgPrice, sb.kpiJPY, "", nil, "Tax-included MSRP"},
		{"Products with Size Chart Tables", fmt.Sprintf(`=COUNTIF(%s!AJ3:AJ%d,">0")`, sheetProducts, pLast), nil, float64(nWithSC), sb.kpiInt, fmt.Sprintf("=B%d/$B$%d", row+3, kpiStart), ratio(nWithSC, c.products), fmt.Sprintf("%d products carry actual garment-measurement rows", withGarment)},
		{"Ordered Size Chart Rows (Total)", fmt.Sprintf("=COUNTA(%s!A3:A%d)", sheetSizeChart, sLast), nil, float64(c.sizeRows), sb.kpiInt, "", nil, "garment-measurement (実寸サイズ) + matching size-guide"},
		{"Actual Garment Measurement Rows", fmt.Sprintf(`=COUNTIF(%s!C3:C%d,"garment-measurement")`, sheetSizeChart, sLast), nil, float64(c.garmentRows), sb.kpiInt, fmt.Sprintf("=B%d/$B$%d", row+5, kpiStart+4), ratio(c.garmentRows, c.sizeRows), "Product-specific 実寸サイズ rows (Sequence #1..N); all 12 keys normalized"},
		{"Gallery Image Rows (Total)", fmt.Sprintf("=COUNTA(%s!A3:A%d)", sheetImages, imgLast), nil, float64(c.imageRows), sb.kpiInt, "", nil, "1NF unique images (w_600/w_1200 dupes collapsed); every URL clickable"},
		{"Coordinated Product Rows (CTL)", fmt.Sprintf("=COUNTA(%s!A3:A%d)", sheetCoordinated, ctlLast), nil, float64(c.ctlRows), sb.kpiInt, "", nil, "Complete The Look pairings (YMAL excluded); live Discount %"},
		{"Products with Review Statistics (Global)", fmt.Sprintf(`=COUNTIF(%s!AQ3:AQ%d,">0")`, sheetProducts, pLast), nil, float64(nWithStats), sb.kpiInt, fmt.Sprintf("=B%d/$B$%d", row+8, kpiStart), ratio(nWithStats, c.products), fmt.Sprintf("%d products have Sense of Size; %d have JP ratings", withSense, jaProds)},
		{"Customer Review Rows (Total)", fmt.Sprintf("=COUNTA(%s!A3:A%d)", sheetReviews, rLast), nil, float64(c.reviewRows), sb.kpiInt, "", nil, fmt.Sprintf("%d unique Review IDs (shared model_number colorways; latest 10/product)", c.uniqueReviews)},
		{"Products with Individual Reviews", fmt.Sprintf(`=COUNTIF(%s!AM3:AM%d,">0")`, sheetProducts, pLast), nil, float64(nWithRev), sb.kpiInt, fmt.Sprintf("=B%d/$B$%d", row+10, kpiStart), ratio(nWithRev, c.products), fmt.Sprintf("ja_JP: %d prods (%d rows); en* fallback: %d prods (%d rows)", jaProds, jaRows, enProds, enRows)},
		{"Products with Descriptions", fmt.Sprintf(`=COUNTIF(%s!AF3:AF%d,"<>")`, sheetProducts, pLast), nil, float64(nWithDesc), sb.kpiInt, fmt.Sprintf("=B%d/$B$%d", row+11, kpiStart), ratio(nWithDesc, c.products), "Title, bullets & full body text"},
		{"Audit Jobs Completed", fmt.Sprintf(`=COUNTIF(%s!C3:C%d,"COMPLETED")`, sheetAudit, aLast), nil, float64(nAuditDone), sb.kpiInt, fmt.Sprintf("=B%d/$B$%d", row+12, kpiStart), ratio(nAuditDone, c.products), "WAL state-machine verified jobs"},
	}

	for _, k := range kpis {
		if err := writeSummaryWideRow(f, row, k.label, k.formula, k.val, k.valStyl, k.share, k.notes, sb); err != nil {
			return err
		}
		if k.formula != "" {
			fc.setFloat(sheetSummary, fmt.Sprintf("B%d", row), k.cachedNum)
		}
		if k.shareNum != nil {
			fc.setFloat(sheetSummary, fmt.Sprintf("C%d", row), *k.shareNum)
		}
		row++
	}

	// Division Breakdown
	row++
	if err := writeSummaryWideHdr(f, row, "Breakdown by Division", "Count", "Share %", "Notes", sb.sectionHdr); err != nil {
		return err
	}
	row++
	for _, k := range sortedKeys(divCounts) {
		note := ""
		switch k {
		case "clothing":
			note = "Tops & bottoms (per-product garment measurements)"
		case "shoes":
			note = "Footwear (size-chart-NA; Size/Width review ratings)"
		case "accessories":
			note = "No garment measurement chart applicable"
		}
		if err := writeSummaryWideRow(f, row, k, fmt.Sprintf(`=COUNTIF(%s!G3:G%d,"%s")`, sheetProducts, pLast, k), nil, sb.kpiInt, fmt.Sprintf("=B%d/$B$%d", row, kpiStart), note, sb); err != nil {
			return err
		}
		fc.setInt(sheetSummary, fmt.Sprintf("B%d", row), divCounts[k])
		fc.setFloat(sheetSummary, fmt.Sprintf("C%d", row), *ratio(divCounts[k], c.products))
		row++
	}

	// Category Breakdown
	row++
	if err := writeSummaryWideHdr(f, row, "Breakdown by Category", "Count", "Share %", "Notes", sb.sectionHdr); err != nil {
		return err
	}
	row++
	for _, k := range sortedKeys(catCounts) {
		if err := writeSummaryWideRow(f, row, k, fmt.Sprintf(`=COUNTIF(%s!F3:F%d,"%s")`, sheetProducts, pLast, k), nil, sb.kpiInt, fmt.Sprintf("=B%d/$B$%d", row, kpiStart), "", sb); err != nil {
			return err
		}
		fc.setInt(sheetSummary, fmt.Sprintf("B%d", row), catCounts[k])
		fc.setFloat(sheetSummary, fmt.Sprintf("C%d", row), *ratio(catCounts[k], c.products))
		row++
	}

	// Gender Breakdown
	row++
	if err := writeSummaryWideHdr(f, row, "Breakdown by Gender (within /men/ listing)", "Count", "Share %", "Notes", sb.sectionHdr); err != nil {
		return err
	}
	row++
	for _, k := range sortedKeys(genderCounts) {
		note := "Storefront /men/ listing includes Men's (M) & Unisex (U)"
		if k == "M" {
			note = "Men's-specific models"
		} else if k == "U" {
			note = "Unisex models listed under adidas.jp/men/"
		}
		if err := writeSummaryWideRow(f, row, k, fmt.Sprintf(`=COUNTIF(%s!J3:J%d,"%s")`, sheetProducts, pLast, k), nil, sb.kpiInt, fmt.Sprintf("=B%d/$B$%d", row, kpiStart), note, sb); err != nil {
			return err
		}
		fc.setInt(sheetSummary, fmt.Sprintf("B%d", row), genderCounts[k])
		fc.setFloat(sheetSummary, fmt.Sprintf("C%d", row), *ratio(genderCounts[k], c.products))
		row++
	}

	// Pipeline Telemetry
	row++
	if err := writeSummaryWideHdr(f, row, "Pipeline Telemetry", "Value", "", "Source", sb.sectionHdr); err != nil {
		return err
	}
	row++
	metricRows := []struct {
		label string
		key   string
		src   string
		numF  int
	}{
		{"Elapsed Time (seconds)", "uptime_seconds", "Replay/crawl runtime", sb.evenDec1},
		{"Jobs Completed", "completed", "WAL terminal COMPLETED", sb.kpiInt},
		{"Jobs Failed Permanent", "failed_permanent", "DLQ count", sb.kpiInt},
		{"Jobs Pending Manual Review", "manual_review", "WAF/exhausted count", sb.kpiInt},
		{"Duplicates Dropped (LRU)", "deduplicated", "BoundedSet dedup", sb.kpiInt},
		{"Corrupt/Invalid Input Lines Skipped", "skipped_lines", "Replay sanitizer", sb.kpiInt},
		{"Heap Live Objects (MiB)", "heap_alloc_mib", "Non-STW runtime/metrics", sb.evenDec1},
		{"Active Goroutines at Exit", "goroutines", "Zero-leak check", sb.kpiInt},
	}
	for _, mr := range metricRows {
		val := opts.Metrics[mr.key]
		if val == nil {
			val = 0
		}
		if err := writeSummaryWideRow(f, row, mr.label, "", val, mr.numF, "", mr.src, sb); err != nil {
			return err
		}
		row++
	}

	// Methodology & Spreadsheet Design Notes
	row++
	_ = f.SetRowHeight(sheetSummary, row, 22)
	_ = f.MergeCell(sheetSummary, fmt.Sprintf("A%d", row), fmt.Sprintf("F%d", row))
	_ = f.SetCellValue(sheetSummary, fmt.Sprintf("A%d", row), "Spreadsheet Design Rationale & Storefront Migration Notes")
	_ = f.SetCellStyle(sheetSummary, fmt.Sprintf("A%d", row), fmt.Sprintf("F%d", row), sb.sectionHdr)
	row++

	rowHeightNote := "Fixed 40pt row height keeps scanning compact; full text is viewable in the formula bar."
	if len(opts.Thumbnails) > 0 {
		rowHeightNote = "Fixed 66pt row height fits single-cell clickable thumbnails cleanly; full text is viewable in the formula bar."
	}
	missingGarment := divCounts["clothing"] - withGarment
	notes := []string{
		"1. Normalized 1NF Relational Model: One-to-many entities (SizeChart, ProductImages, CoordinatedProducts, Reviews) live on dedicated sheets linked by Product ID. Products includes live COUNTIF/COUNTIFS totals (Image Count, Size Chart Rows, Garment Rows, CTL Count, Review Rows).",
		"2. Spec-Order Column Grouping & DB-Readiness: Products orders columns in spec reading order under Row-1 colored section bands; all 6 data sheets define Row-2 OOXML Tables (tbl*; use header=1 / skiprows=1 in pandas/DuckDB). Empty numeric cells are true blanks (nil), and formulas include cached <v> values. " + rowHeightNote,
		fmt.Sprintf("3. Ordered Size Information (12/12 Keys Normalized): SizeChart splits shoulder-seam Sleeve (袖丈) from Raglan/Total Sleeve (ラグラン・総袖丈), adds Cuff Width (袖口幅) and Hood Length (フード長さ), keeps Sequence #1..N, and flags the %d clothing item(s) lacking upstream garment-measurement in Missing Sections.", missingGarment),
		fmt.Sprintf("4. Reviews Scope (JP vs Global) & Sub-Ratings: JP Rating (Avg) & JP Reviews match the live www.adidas.jp product page (from taxonomy rating/ratingCount). Global Rating / Total Reviews / Recommended come from /gw/prd/reviews/.../statistics/... (cross-locale Bazaarvoice syndication; JP-only recommendation totals are not exposed). Fetches the latest 10 reviews/product (ja_JP: %d prods / %d rows; en* fallback: %d prods / %d rows). Recommended is a native Excel boolean; upstream Japanese id='Comfort' / label='幅' is normalized to Width Avg (/5).", jaProds, jaRows, enProds, enRows),
		"5. Native OOXML Hyperlinks & Media: All Product/Image URLs (incl. every gallery image in ProductImages) and Summary tab links use native OOXML <hyperlink> tags (Protected-View safe, 2,079-char cap). Duplicate w_600/w_1200 image transforms are collapsed to unique assets. Workbook sets fullCalcOnLoad=true and OWASP formula-injection escaping.",
		fmt.Sprintf("6. Storefront Quirks Disclosed: Non-men pet-wear accessories (ペットウエア) surfaced by adidas.jp's /men/ taxonomy are automatically excluded via adidas.IsPetWear. Reviews lists product×review joins (%d rows / %d unique Review IDs) because reviews are shared across model_number colorways. True Excel percentages (0.0%%, 0–1 decimal) are used throughout.", c.reviewRows, c.uniqueReviews),
	}
	for _, n := range notes {
		_ = f.SetRowHeight(sheetSummary, row, estimateRowHeight(28, 72, wrappedLines(n, 145)))
		_ = f.MergeCell(sheetSummary, fmt.Sprintf("A%d", row), fmt.Sprintf("F%d", row))
		_ = f.SetCellValue(sheetSummary, fmt.Sprintf("A%d", row), safeCell(n))
		_ = f.SetCellStyle(sheetSummary, fmt.Sprintf("A%d", row), fmt.Sprintf("F%d", row), sb.noteText)
		row++
	}
	return nil
}

func writeSummaryWideHdr(f *excelize.File, row int, a, b, c, d string, style int) error {
	if err := f.SetRowHeight(sheetSummary, row, 22); err != nil {
		return err
	}
	_ = f.MergeCell(sheetSummary, fmt.Sprintf("D%d", row), fmt.Sprintf("F%d", row))
	_ = f.SetCellValue(sheetSummary, fmt.Sprintf("A%d", row), a)
	_ = f.SetCellValue(sheetSummary, fmt.Sprintf("B%d", row), b)
	_ = f.SetCellValue(sheetSummary, fmt.Sprintf("C%d", row), c)
	_ = f.SetCellValue(sheetSummary, fmt.Sprintf("D%d", row), d)
	return f.SetCellStyle(sheetSummary, fmt.Sprintf("A%d", row), fmt.Sprintf("F%d", row), style)
}

func writeSummaryWideRow(f *excelize.File, row int, label, formula string, val any, valStyl int, share, notes string, sb styleBook) error {
	_ = f.SetRowHeight(sheetSummary, row, 19)
	_ = f.MergeCell(sheetSummary, fmt.Sprintf("D%d", row), fmt.Sprintf("F%d", row))
	_ = f.SetCellValue(sheetSummary, fmt.Sprintf("A%d", row), safeCell(label))
	_ = f.SetCellStyle(sheetSummary, fmt.Sprintf("A%d", row), fmt.Sprintf("A%d", row), sb.kpiLabel)
	if formula != "" {
		_ = f.SetCellFormula(sheetSummary, fmt.Sprintf("B%d", row), strings.TrimPrefix(formula, "="))
	} else {
		_ = f.SetCellValue(sheetSummary, fmt.Sprintf("B%d", row), val)
	}
	_ = f.SetCellStyle(sheetSummary, fmt.Sprintf("B%d", row), fmt.Sprintf("B%d", row), valStyl)
	if strings.HasPrefix(share, "=") {
		_ = f.SetCellFormula(sheetSummary, fmt.Sprintf("C%d", row), strings.TrimPrefix(share, "="))
		_ = f.SetCellStyle(sheetSummary, fmt.Sprintf("C%d", row), fmt.Sprintf("C%d", row), sb.kpiPct)
	} else if share == "1.0" {
		_ = f.SetCellValue(sheetSummary, fmt.Sprintf("C%d", row), 1.0)
		_ = f.SetCellStyle(sheetSummary, fmt.Sprintf("C%d", row), fmt.Sprintf("C%d", row), sb.kpiPct)
	} else {
		_ = f.SetCellValue(sheetSummary, fmt.Sprintf("C%d", row), "")
		_ = f.SetCellStyle(sheetSummary, fmt.Sprintf("C%d", row), fmt.Sprintf("C%d", row), sb.kpiText)
	}
	_ = f.SetCellValue(sheetSummary, fmt.Sprintf("D%d", row), safeCell(notes))
	return f.SetCellStyle(sheetSummary, fmt.Sprintf("D%d", row), fmt.Sprintf("F%d", row), sb.kpiText)
}

func writeFieldGuideSheet(f *excelize.File, products []domain.ProductRecord, sb styleBook, c summaryCounts) error {
	showGrid := false
	_ = f.SetSheetView(sheetFieldGuide, 0, &excelize.ViewOptions{ShowGridLines: &showGrid})
	widths := map[string]float64{"A": 10, "B": 28, "C": 36, "D": 34, "E": 21, "F": 48}
	for col, w := range widths {
		_ = f.SetColWidth(sheetFieldGuide, col, col, w)
	}
	_ = f.SetRowHeight(sheetFieldGuide, 1, 32)
	_ = f.SetRowHeight(sheetFieldGuide, 2, 20)
	_ = f.MergeCell(sheetFieldGuide, "A1", "F1")
	_ = f.MergeCell(sheetFieldGuide, "A2", "F2")
	_ = f.SetCellValue(sheetFieldGuide, "A1", "Field Guide & Specification Mapping — Catalog Schema")
	_ = f.SetCellStyle(sheetFieldGuide, "A1", "F1", sb.banner)
	_ = f.SetCellValue(sheetFieldGuide, "A2", "Complete mapping from every specification requirement (pages 1–6) to live www.adidas.jp JSON APIs and workbook sheet/column organization")
	_ = f.SetCellStyle(sheetFieldGuide, "A2", "F2", sb.bannerSub)

	headers := []string{"Spec Ref", "Required Item", "Live www.adidas.jp API Source", "Workbook Sheet & Column(s)", "Live Coverage", "Organization & Storefront Notes"}
	_ = f.SetRowHeight(sheetFieldGuide, 4, 24)
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue(sheetFieldGuide, col+"4", h)
	}
	_ = f.SetCellStyle(sheetFieldGuide, "A4", "F4", sb.header)

	var withSC, withGarment, withModelFit, withSpec, withCare, withStats, withSense, withRev, withAI, withInStock int
	var nClothing, nShoes, nAccessories, jaProds, enProds, jaRows, enRows int
	for _, p := range products {
		switch strings.ToLower(p.Division) {
		case "clothing":
			nClothing++
		case "shoes":
			nShoes++
		case "accessories":
			nAccessories++
		}
		if p.AvailabilityState == "IN_STOCK" {
			withInStock++
		}
		if len(p.SizeChartTables) > 0 {
			withSC++
			for _, t := range p.SizeChartTables {
				if t.SourceType == "garment-measurement" {
					withGarment++
					break
				}
			}
		}
		if len(p.ModelFitInfo) > 0 {
			withModelFit++
		}
		if len(p.SpecialFunctions) > 0 {
			withSpec++
		}
		if len(p.CareInstructions) > 0 {
			withCare++
		}
		if p.ReviewSummary.TotalReviewCount > 0 {
			withStats++
		}
		if p.SenseOfSizeLabel != "" {
			withSense++
		}
		if len(p.Reviews) > 0 {
			withRev++
			isJA := false
			for _, rv := range p.Reviews {
				if strings.HasPrefix(strings.ToLower(rv.Locale), "ja") {
					isJA = true
					jaRows++
				} else {
					enRows++
				}
			}
			if isJA {
				jaProds++
			} else {
				enProds++
			}
		}
		if p.ReviewSummary.AISummaryText != "" {
			withAI++
		}
	}
	n := max(1, len(products))
	cov := func(k int) string {
		return fmt.Sprintf("%d / %d (%.1f%%)", k, len(products), float64(k)*100/float64(n))
	}

	divOrderNote := fmt.Sprintf("Sorted clothing (%d) -> shoes (%d) so rich apparel charts appear first.", nClothing, nShoes)
	scFlagNote := fmt.Sprintf("Shoes (%d) flagged as size_chart_not_applicable.", nShoes)
	if nAccessories > 0 {
		divOrderNote = fmt.Sprintf("Sorted clothing (%d) -> shoes (%d) -> accessories (%d) so rich apparel charts appear first.", nClothing, nShoes, nAccessories)
		scFlagNote = fmt.Sprintf("Shoes (%d) & accessories (%d) flagged.", nShoes, nAccessories)
	}
	type guideRow struct{ ref, item, api, dest, coverage, note string }
	rows := []guideRow{
		{"p.1", "Men's Product URL (200–300)", "/api/search/tf/taxonomy (shop.adidas.jp 301 -> www.adidas.jp)", "Products → Product Detail URL (col D)", cov(len(products)), "Product ID = 品番 (e.g. HB9386); Model Number = family code. Native OOXML hyperlinks (100% clickable, 2,079-char limit)."},
		{"p.2", "Breadcrumb (Category)", "taxonomy breadcrumbs[] / detail plp_url", "Products → Breadcrumb (Category)", cov(len(products)), "Matches live www.adidas.jp PDP breadcrumbs joined with ' > ' (deeper paths in older briefs reflect a prior site design). Non-men pet-wear (ペットウエア) excluded via adidas.IsPetWear."},
		{"p.2", "Image URL(s) & Preview", "detail _embedded.thumbnail_image & gallery_media[]", "ProductImages sheet (1NF, clickable) + Products → Z:AB", fmt.Sprintf("%d rows", c.imageRows), "Every gallery image has its own clickable native OOXML hyperlink row in ProductImages (w_600/w_1200 duplicates collapsed); redundant newline-separated All Image URLs column removed from Products. Products!AA thumbnail is visual-only."},
		{"p.2", "Category & Division", "detail category, division, product_type, sport_ids, gender", "Products → Category, Division, Product Types, Sport, Gender", cov(len(products)), divOrderNote},
		{"p.2", "Product Name & Color", "detail product_name, subtitle, color", "Products → Product Name, Subtitle, Color, Total Colors", cov(len(products)), "Exact Japanese/English storefront titles preserved."},
		{"p.2", "Pricing (MSRP / Sale / Ex-VAT)", "detail original_price, pricing.info[] (SALE/ORIGINAL)", "Products → Currency, Original/Sale/Ex-VAT (JPY), Sale %", cov(len(products)), "Sale % is a live Excel formula (=IF(O3>0,(P3-O3)/O3,0)) formatted as true percentage."},
		{"p.2", "Available Size & Status", "/api/products/{id}/availability", "Products → Availability Status, Available Sizes, All Sizes", cov(withInStock), "PREVIEW (unreleased) items excluded from Available Sizes and flagged with amber badge."},
		{"p.2", "Sense of Size (Fit)", "review stats ratings_averages (Fit / Size / Width) + gallery fit", "Products → Sense of Size (Fit/Size), Model Fit Info", cov(withSense), fmt.Sprintf("Consistently Japanese labels. Model Fit Info populated on %d products. Footwear uses Size/Width ratings.", withModelFit)},
		{"p.2", "Coordinated Products (CTL)", "/gw/prd/recommendations/products/{id}/ctl,ymal (rec_type='ctl')", "CoordinatedProducts sheet (1NF) + Products.CTL Count", fmt.Sprintf("%d rows", c.ctlRows), "Separate sheet avoids duplicating 4–6 items inside one cell. Live Discount % + native OOXML hyperlinks."},
		{"p.3", "Description Title & Subtitle", "detail description.title, description.subtitle", "Products → Description Title (AC), Description Subtitle (AD)", cov(len(products)), "Note: adidas.jp's description.title mirrors Product Name; the bold headline/tagline above the narrative lives in Description Subtitle (AD)."},
		{"p.3", "General Description (Bullets)", "detail description.bullets[]", "Products → Description Bullets", cov(len(products)), "Itemized bullet points separated by newlines inside cell (standalone '-' bullets filtered)."},
		{"p.3", "General Description (Text)", "detail description.text", "Products → General Description", cov(len(products)), "Full narrative description text."},
		{"p.3", "Size Chart (Ordered Sequence)", "/size-chart/api/size-chart/{id}?locale=ja_JP&productId={id}", "SizeChart sheet (1NF, 12/12 keys) + Products.Size Summary", cov(withSC), fmt.Sprintf("%d/%d apparel have real garment-measurement (実寸サイズ) tables (%d total rows). Splits 袖丈 vs ラグラン・総袖丈; adds 袖口幅 & フード長さ. %s", withGarment, nClothing, c.sizeRows, scFlagNote)},
		{"p.3–4", "Special Functions & Care", "detail features[], description.highlights[], ecomTechnologies[], care", "Products → Special Functions, Care Instructions", cov(withSpec), fmt.Sprintf("Tech slugs formatted cleanly (HEAT.RDY, CLIMACOOL, OrthoLite, etc.). Care populated on %d products.", withCare)},
		{"p.4", "Rating, Count & Recommended %", "taxonomy rating/ratingCount (JP) + /gw/prd/reviews/{id}/statistics/{modelNumber} (Global)", "Products → JP Rating/Reviews (AN:AO) + Global Rating/Reviews/Rec (AP:AT)", cov(withStats), "JP Rating & JP Reviews match the live JP product page (ratingCount: -99 -> 0). Global columns carry cross-locale syndication stats incl. Recommended Rate (%) (0–1 decimal formatted as 0.0%)."},
		{"p.4–5", "Individual Reviews", "/api/models/{model}/reviews (ja* primary; en* fallback)", "Reviews sheet (1NF, 19 cols) + Products.Review Rows", cov(withRev), fmt.Sprintf("Latest 10/product: %d rows (%d unique Review IDs; ja_JP=%d prods/%d rows, en*=%d prods/%d rows). Includes Reviewed Color; CJK dynamic row heights up to 409pt.", c.reviewRows, c.uniqueReviews, jaProds, jaRows, enProds, enRows)},
		{"p.5", "Sub-Ratings (Fit/Size/Length/Width/Comfort/Quality)", "review stats ratings_averages[] (per-review Fit/Length/Quality/Comfort absent)", "Products cols AU:AZ + Reviews cols N..S (Product Avg Context)", cov(withSense), "Upstream JP API sends id='Comfort' with label='幅' (narrow–wide); normalized into Width Avg (/5). customQuestions carries no per-review fit sub-ratings."},
		{"p.5", "AI Review Summary", "/api/models/{model}/reviews (reviewSummaries.summary)", "Products → AI Review Summary", cov(withAI), "Included where storefront provides generated summary bullets."},
		{"p.6", "Keywords (1 column, comma-separated)", "Synthesized from JP breadcrumbs/plp_url/sports/tech (legacy tag cloud removed)", "Products → Keywords (comma-separated)", cov(len(products)), "Comma-separated in one single cell per spec p.6; drops raw English division slugs & formats tech/sport tags."},
		{"Audit", "Crawl Durability & State Machine", "Internal fsync WAL store + lease fencing", "CrawlAudit sheet + Products.Missing Sections", fmt.Sprintf("%d / %d", c.auditRows, c.auditRows), "Proves zero silent failures, terminal COMPLETED states, and exact missing-section reasons (incl. garment_measurement_unavailable)."},
	}

	r := 5
	for i, gr := range rows {
		odd := i%2 == 1
		txt, wrap, _, _, _, _, ctr := pickRowStyles(sb, odd)
		_ = f.SetRowHeight(sheetFieldGuide, r, estimateRowHeight(24, 90, max(wrappedLines(gr.note, 52), wrappedLines(gr.dest, 34), wrappedLines(gr.api, 34))))
		_ = f.SetCellValue(sheetFieldGuide, fmt.Sprintf("A%d", r), gr.ref)
		_ = f.SetCellStyle(sheetFieldGuide, fmt.Sprintf("A%d", r), fmt.Sprintf("A%d", r), ctr)
		_ = f.SetCellValue(sheetFieldGuide, fmt.Sprintf("B%d", r), gr.item)
		_ = f.SetCellStyle(sheetFieldGuide, fmt.Sprintf("B%d", r), fmt.Sprintf("B%d", r), wrap)
		_ = f.SetCellValue(sheetFieldGuide, fmt.Sprintf("C%d", r), gr.api)
		_ = f.SetCellStyle(sheetFieldGuide, fmt.Sprintf("C%d", r), fmt.Sprintf("C%d", r), wrap)
		_ = f.SetCellValue(sheetFieldGuide, fmt.Sprintf("D%d", r), gr.dest)
		_ = f.SetCellStyle(sheetFieldGuide, fmt.Sprintf("D%d", r), fmt.Sprintf("D%d", r), wrap)
		_ = f.SetCellValue(sheetFieldGuide, fmt.Sprintf("E%d", r), gr.coverage)
		_ = f.SetCellStyle(sheetFieldGuide, fmt.Sprintf("E%d", r), fmt.Sprintf("E%d", r), txt)
		_ = f.SetCellValue(sheetFieldGuide, fmt.Sprintf("F%d", r), gr.note)
		_ = f.SetCellStyle(sheetFieldGuide, fmt.Sprintf("F%d", r), fmt.Sprintf("F%d", r), wrap)
		r++
	}
	return f.SetPanes(sheetFieldGuide, &excelize.Panes{Freeze: true, YSplit: 4, TopLeftCell: "A5", ActivePane: "bottomLeft"})
}

func writeStreamGroupBanner(sw *excelize.StreamWriter, groups []colGroup, sb styleBook) error {
	total := 0
	for _, g := range groups {
		total += g.span
	}
	row := make([]any, total)
	type mergeSpan struct{ start, end string }
	merges := make([]mergeSpan, 0, len(groups))
	col := 1
	for _, g := range groups {
		styleID := sb.groupFill[g.color]
		for k := 0; k < g.span; k++ {
			v := ""
			if k == 0 {
				v = g.label
			}
			row[col-1+k] = excelize.Cell{StyleID: styleID, Value: v}
		}
		if g.span > 1 {
			s, _ := excelize.CoordinatesToCellName(col, 1)
			e, _ := excelize.CoordinatesToCellName(col+g.span-1, 1)
			merges = append(merges, mergeSpan{s, e})
		}
		col += g.span
	}
	if err := sw.SetRow("A1", row, excelize.RowOpts{Height: 20}); err != nil {
		return err
	}
	for _, m := range merges {
		if err := sw.MergeCell(m.start, m.end); err != nil {
			return err
		}
	}
	return nil
}

func writeProductsSheet(f *excelize.File, products []domain.ProductRecord, sb styleBook, c summaryCounts, embedImages bool, fc formulaCache) error {
	groups := []colGroup{
		{"1. Identity & Category (Spec p.1–2)", 10, "1E3A8A"},
		{"2. Color, Pricing & Stock (Spec p.2)", 11, "065F46"},
		{"3. Fit & Size Summary (Spec p.2–3)", 4, "0F766E"},
		{"4. Media (Spec p.2)", 3, "4338CA"},
		{"5. Descriptions & Features (Spec p.3)", 6, "334155"},
		{"6. Keywords (Spec p.6)", 1, "6D28D9"},
		{"7. Related Tables (Live Counts)", 4, "0369A1"},
		{"8. Reviews Summary — JP & Global (Spec p.4–5)", 14, "B45309"},
		{"9. Crawl Audit", 3, "475569"},
	}
	headers := []string{
		// 1. Identity & Category (A..J)
		"Product ID", "Model Number", "Product Name", "Product Detail URL",
		"Breadcrumb (Category)", "Category", "Division", "Product Types", "Sport", "Gender",
		// 2. Color, Pricing & Stock (K..U)
		"Subtitle", "Color", "Total Colors", "Currency",
		"Original Price (JPY)", "Sale Price (JPY)", "Price Ex-VAT (JPY)", "Sale %",
		"Availability Status", "Available Sizes", "All Sizes",
		// 3. Fit & Size Summary (V..Y)
		"Sense of Size (Fit/Size)", "Size Chart ID", "Size Summary (実寸優先 / Ordered)", "Model Fit Info",
		// 4. Media (Z..AB) — full gallery lives in 1NF ProductImages sheet (every URL clickable)
		"Primary Image URL", "Image Preview", "Image Count",
		// 5. Descriptions & Features (AC..AH)
		"Description Title", "Description Subtitle", "Description Bullets", "General Description",
		"Special Functions", "Care Instructions",
		// 6. Keywords (AI)
		"Keywords (comma-separated)",
		// 7. Related Tables (AJ..AM) — live COUNTIF/COUNTIFS formulas
		"Size Chart Rows", "Garment Rows", "CTL Count", "Review Rows",
		// 8. Reviews Summary (AN..BA) — JP storefront header first, then Global syndication stats
		"JP Rating (Avg)", "JP Reviews",
		"Global Rating (Avg)", "Global Total Reviews",
		"Global Recommended", "Global Not Recommended", "Global Rec Rate (%)",
		"Fit Avg (/5)", "Size Avg (/5)", "Length Avg (/5)", "Width Avg (/5)", "Comfort Avg (/5)", "Quality Avg (/5)",
		"AI Review Summary",
		// 9. Crawl Audit (BB..BD)
		"Source Taxonomy", "Missing Sections", "Crawled At (UTC)",
	}
	widths := []float64{
		// 1. Identity & Category
		13, 13, 36, 40,
		30, 16, 13, 22, 22, 9,
		// 2. Color, Pricing & Stock
		24, 22, 11, 9,
		15, 15, 15, 9,
		17, 26, 28,
		// 3. Fit & Size Summary
		22, 28, 48, 30,
		// 4. Media (Z=URL, AA=Preview, AB=Count)
		38, 15, 11,
		// 5. Descriptions & Features
		30, 32, 42, 46,
		36, 36,
		// 6. Keywords
		42,
		// 7. Related Tables
		13, 13, 10, 11,
		// 8. Reviews Summary (14 cols)
		12, 11,
		13, 14,
		13, 15, 15,
		10, 10, 11, 10, 12, 11,
		42,
		// 9. Crawl Audit
		32, 30, 27,
	}

	sw, err := f.NewStreamWriter(sheetProducts)
	if err != nil {
		return err
	}
	for i, w := range widths {
		if err := sw.SetColWidth(i+1, i+1, w); err != nil {
			return err
		}
	}
	if err := sw.SetPanes(&excelize.Panes{Freeze: true, XSplit: 1, YSplit: 2, TopLeftCell: "B3", ActivePane: "bottomRight"}); err != nil {
		return err
	}
	if err := writeStreamGroupBanner(sw, groups, sb); err != nil {
		return err
	}
	if err := sw.SetRow("A2", styledHeaderRow(headers, sb.header), excelize.RowOpts{Height: 32}); err != nil {
		return err
	}

	sLast := max(3, c.sizeRows+2)
	imgLast := max(3, c.imageRows+2)
	ctlLast := max(3, c.ctlRows+2)
	rLast := max(3, c.reviewRows+2)

	for i, p := range products {
		odd := i%2 == 1
		txt, wrap, num, jpy, dec1, pct1, ctr := pickRowStyles(sb, odd)
		linkStyl := sb.evenLink
		if odd {
			linkStyl = sb.oddLink
		}
		availBadge := statusBadgeStyle(p.AvailabilityState, sb)

		rowNum := i + 3
		cell, _ := excelize.CoordinatesToCellName(1, rowNum)
		var recRateCell any
		if p.ReviewSummary.RecommendedRatePct != nil {
			recRateCell = *p.ReviewSummary.RecommendedRatePct / 100.0
		}
		salePct := 0.0
		if p.OriginalPriceJPY > 0 {
			salePct = float64(p.SalePriceJPY-p.OriginalPriceJPY) / float64(p.OriginalPriceJPY)
		}
		scCount, gmCount := 0, 0
		for _, t := range p.SizeChartTables {
			scCount += len(t.Rows)
			if t.SourceType == "garment-measurement" {
				gmCount += len(t.Rows)
			}
		}
		fc.setFloat(sheetProducts, fmt.Sprintf("R%d", rowNum), salePct)
		fc.setInt(sheetProducts, fmt.Sprintf("AB%d", rowNum), len(p.ImageURLs))
		fc.setInt(sheetProducts, fmt.Sprintf("AJ%d", rowNum), scCount)
		fc.setInt(sheetProducts, fmt.Sprintf("AK%d", rowNum), gmCount)
		fc.setInt(sheetProducts, fmt.Sprintf("AL%d", rowNum), len(p.CoordinatedProducts))
		fc.setInt(sheetProducts, fmt.Sprintf("AM%d", rowNum), len(p.Reviews))
		row := []any{
			// 1. Identity & Category
			cCell(p.ProductID, ctr),
			cCell(p.ModelNumber, ctr),
			cCell(safeCell(p.ProductName), wrap),
			urlDisplayCell(p.ProductURL, linkStyl, txt),
			cCell(safeCell(strings.Join(p.Breadcrumbs, " > ")), wrap),
			cCell(safeCell(p.Category), txt),
			cCell(safeCell(p.Division), ctr),
			cCell(safeCell(strings.Join(p.ProductType, ", ")), wrap),
			cCell(safeCell(strings.Join(p.SportIDs, ", ")), wrap),
			cCell(p.Gender, ctr),
			// 2. Color, Pricing & Stock
			cCell(safeCell(p.Subtitle), wrap),
			cCell(safeCell(p.Color), wrap),
			cCell(p.TotalColors, num),
			cCell(p.Currency, ctr),
			cCell(p.OriginalPriceJPY, jpy),
			cCell(p.SalePriceJPY, jpy),
			cCell(p.PriceNoVatJPY, jpy),
			excelize.Cell{StyleID: pct1, Formula: fmt.Sprintf("IF(O%d>0,(P%d-O%d)/O%d,0)", rowNum, rowNum, rowNum, rowNum)},
			cCell(p.AvailabilityState, availBadge),
			cCell(safeCell(strings.Join(p.AvailableSizes, ", ")), wrap),
			cCell(safeCell(strings.Join(p.AllSizes, ", ")), wrap),
			// 3. Fit & Size Summary
			cCell(safeCell(p.SenseOfSizeLabel), txt),
			cCell(safeCell(p.SizeChartID), txt),
			cCell(safeCell(formatSizeChartCompact(p.SizeChartTables)), wrap),
			cCell(safeCell(formatModelFit(p.ModelFitInfo)), wrap),
			// 4. Media (full gallery lives in 1NF ProductImages sheet)
			urlDisplayCell(p.PrimaryImageURL, linkStyl, txt),
			cCell(nil, ctr), // populated with auto-sized embedded thumbnail in attachNativeHyperlinksAndImages
			excelize.Cell{StyleID: num, Formula: fmt.Sprintf("COUNTIF(%s!$A$3:$A$%d,A%d)", sheetImages, imgLast, rowNum)},
			// 5. Descriptions & Features
			cCell(safeCell(p.DescriptionTitle), wrap),
			cCell(safeCell(p.DescriptionSubtitle), wrap),
			cCell(safeCell(strings.Join(p.DescriptionBullets, "\n")), wrap),
			cCell(safeCell(p.DescriptionText), wrap),
			cCell(safeCell(strings.Join(p.SpecialFunctions, "\n")), wrap),
			cCell(safeCell(strings.Join(p.CareInstructions, "\n")), wrap),
			// 6. Keywords
			cCell(safeCell(strings.Join(p.Keywords, ", ")), wrap),
			// 7. Related Tables (live COUNTIF / COUNTIFS)
			excelize.Cell{StyleID: num, Formula: fmt.Sprintf("COUNTIF(%s!$A$3:$A$%d,A%d)", sheetSizeChart, sLast, rowNum)},
			excelize.Cell{StyleID: num, Formula: fmt.Sprintf(`COUNTIFS(%s!$A$3:$A$%d,A%d,%s!$C$3:$C$%d,"garment-measurement")`, sheetSizeChart, sLast, rowNum, sheetSizeChart, sLast)},
			excelize.Cell{StyleID: num, Formula: fmt.Sprintf("COUNTIF(%s!$A$3:$A$%d,A%d)", sheetCoordinated, ctlLast, rowNum)},
			excelize.Cell{StyleID: num, Formula: fmt.Sprintf("COUNTIF(%s!$A$3:$A$%d,A%d)", sheetReviews, rLast, rowNum)},
			// 8. Reviews Summary (JP storefront first, then Global syndication stats)
			cCell(optFloat(p.ReviewSummary.JapaneseAverageRating), dec1),
			cCell(p.ReviewSummary.JapaneseReviewCount, num),
			cCell(optFloat(p.ReviewSummary.AverageRating), dec1),
			cCell(p.ReviewSummary.TotalReviewCount, num),
			cCell(p.ReviewSummary.RecommendedCount, num),
			cCell(p.ReviewSummary.NotRecommendedCount, num),
			cCell(recRateCell, pct1),
			cCell(optSubRating(p.ReviewSummary.FitRating), dec1),
			cCell(optSubRating(p.ReviewSummary.SizeRating), dec1),
			cCell(optSubRating(p.ReviewSummary.LengthRating), dec1),
			cCell(optSubRating(p.ReviewSummary.WidthRating), dec1),
			cCell(optSubRating(p.ReviewSummary.ComfortRating), dec1),
			cCell(optSubRating(p.ReviewSummary.QualityRating), dec1),
			cCell(safeCell(p.ReviewSummary.AISummaryText), wrap),
			// 9. Crawl Audit
			cCell(safeCell(p.SourceTaxonomy), txt),
			cCell(safeCell(strings.Join(p.MissingSections, ", ")), wrap),
			cCell(p.CrawledAt, ctr),
		}
		rowHeight := 40.0
		if embedImages {
			rowHeight = 66.0 // ~88px tall so auto-sized square thumbnails sit cleanly with margins
		}
		if err := sw.SetRow(cell, row, excelize.RowOpts{Height: rowHeight}); err != nil {
			return err
		}
	}
	lastCol, _ := excelize.ColumnNumberToName(len(headers))
	if err := addStreamAutoFilterTable(sw, "tblProducts", fmt.Sprintf("A2:%s%d", lastCol, max(3, len(products)+2))); err != nil {
		return err
	}
	return sw.Flush()
}

func writeSizeChartSheet(f *excelize.File, products []domain.ProductRecord, sb styleBook) (totalRows, garmentRows int, err error) {
	groups := []colGroup{
		{"1. Product & Chart Source", 5, "0F766E"},
		{"2. Size Order (Spec p.3)", 2, "115E59"},
		{"3. Normalized Measurements — All 12/12 Keys (cm)", 11, "1E3A8A"},
		{"4. Full Ordered Line", 1, "334155"},
	}
	headers := []string{
		"Product ID", "Product Name", "Source Type", "Section Title", "Size Chart ID",
		"Sequence #", "Label Size",
		"Chest (胸囲)", "Back Length (うしろ着丈)", "Sleeve (袖丈)", "Raglan / Total Sleeve (ラグラン・総袖丈)",
		"Cuff Width (袖口幅)", "Hood Length (フード長さ)",
		"Waist (ウエスト)", "Rise (股上)", "Inseam (股下)", "Hip (ヒップ)", "Hem (裾回り)",
		"All Measurements (Ordered)",
	}
	widths := []float64{
		13, 44, 21, 16, 28,
		11, 13,
		13, 16, 12, 20,
		13, 14,
		14, 12, 13, 13, 13,
		78,
	}
	sw, err := f.NewStreamWriter(sheetSizeChart)
	if err != nil {
		return 0, 0, err
	}
	for i, w := range widths {
		if err := sw.SetColWidth(i+1, i+1, w); err != nil {
			return 0, 0, err
		}
	}
	if err := sw.SetPanes(&excelize.Panes{Freeze: true, YSplit: 2, TopLeftCell: "A3", ActivePane: "bottomLeft"}); err != nil {
		return 0, 0, err
	}
	if err := writeStreamGroupBanner(sw, groups, sb); err != nil {
		return 0, 0, err
	}
	if err := sw.SetRow("A2", styledHeaderRow(headers, sb.header), excelize.RowOpts{Height: 30}); err != nil {
		return 0, 0, err
	}

	rowNum := 3
	for _, p := range products {
		for _, tbl := range p.SizeChartTables {
			for _, r := range tbl.Rows {
				odd := (rowNum % 2) == 0
				txt, wrap, num, _, _, _, ctr := pickRowStyles(sb, odd)
				srcStyle := sb.badgeGreen
				if tbl.SourceType != "garment-measurement" {
					srcStyle = sb.badgeAmber
				} else {
					garmentRows++
				}
				allMeas := strings.Join(r.OrderedPairs, " | ")
				cell, _ := excelize.CoordinatesToCellName(1, rowNum)
				row := []any{
					cCell(p.ProductID, ctr),
					cCell(safeCell(p.ProductName), wrap),
					cCell(tbl.SourceType, srcStyle),
					cCell(safeCell(tbl.SectionTitle), ctr),
					cCell(safeCell(tbl.ChartID), txt),
					cCell(r.SequenceOrder, num),
					cCell(safeCell(r.LabelSize), ctr),
					cCell(safeCell(firstNonEmpty(r.Measurements, "胸囲")), ctr),
					cCell(safeCell(firstNonEmpty(r.Measurements, "うしろ着丈", "着丈")), ctr),
					cCell(safeCell(firstNonEmpty(r.Measurements, "袖丈")), ctr),
					cCell(safeCell(firstNonEmpty(r.Measurements, "ラグラン袖丈", "総袖丈")), ctr),
					cCell(safeCell(firstNonEmpty(r.Measurements, "袖口幅")), ctr),
					cCell(safeCell(firstNonEmpty(r.Measurements, "フード長さ")), ctr),
					cCell(safeCell(firstNonEmpty(r.Measurements, "ウエスト", "ウェスト")), ctr),
					cCell(safeCell(firstNonEmpty(r.Measurements, "股上")), ctr),
					cCell(safeCell(firstNonEmpty(r.Measurements, "股下")), ctr),
					cCell(safeCell(firstNonEmpty(r.Measurements, "ヒップ")), ctr),
					cCell(safeCell(firstNonEmpty(r.Measurements, "裾回り")), ctr),
					cCell(safeCell(allMeas), wrap),
				}
				rowH := estimateRowHeight(19, 64, max(wrappedLines(allMeas, 68), wrappedLines(p.ProductName, 36)))
				if err := sw.SetRow(cell, row, excelize.RowOpts{Height: rowH}); err != nil {
					return 0, 0, err
				}
				rowNum++
				totalRows++
			}
		}
	}
	if err := addStreamAutoFilterTable(sw, "tblSizeChart", fmt.Sprintf("A2:S%d", max(3, rowNum-1))); err != nil {
		return 0, 0, err
	}
	if err := sw.Flush(); err != nil {
		return 0, 0, err
	}
	return totalRows, garmentRows, nil
}

func writeProductImagesSheet(f *excelize.File, products []domain.ProductRecord, sb styleBook) (int, error) {
	groups := []colGroup{
		{"1. Parent Product", 3, "1E3A8A"},
		{"2. Order & Primary Flag", 2, "0F766E"},
		{"3. Clickable Image Links (OOXML)", 2, "4338CA"},
	}
	headers := []string{
		"Product ID", "Model Number", "Product Name",
		"Sequence #", "Is Primary",
		"Image URL", "Product Detail URL",
	}
	widths := []float64{13, 14, 34, 12, 12, 58, 52}
	sw, err := f.NewStreamWriter(sheetImages)
	if err != nil {
		return 0, err
	}
	for i, w := range widths {
		if err := sw.SetColWidth(i+1, i+1, w); err != nil {
			return 0, err
		}
	}
	if err := sw.SetPanes(&excelize.Panes{Freeze: true, YSplit: 2, TopLeftCell: "A3", ActivePane: "bottomLeft"}); err != nil {
		return 0, err
	}
	if err := writeStreamGroupBanner(sw, groups, sb); err != nil {
		return 0, err
	}
	if err := sw.SetRow("A2", styledHeaderRow(headers, sb.header), excelize.RowOpts{Height: 28}); err != nil {
		return 0, err
	}
	rowNum := 3
	for _, p := range products {
		for seq, imgURL := range p.ImageURLs {
			odd := (rowNum % 2) == 0
			txt, wrap, num, _, _, _, ctr := pickRowStyles(sb, odd)
			linkStyl := sb.evenLink
			if odd {
				linkStyl = sb.oddLink
			}
			isPrimary := seq == 0
			primStyl := ctr
			if isPrimary {
				primStyl = sb.badgeGreen
			}
			cell, _ := excelize.CoordinatesToCellName(1, rowNum)
			row := []any{
				cCell(p.ProductID, ctr),
				cCell(p.ModelNumber, ctr),
				cCell(safeCell(p.ProductName), wrap),
				cCell(seq+1, num),
				cCell(isPrimary, primStyl),
				urlDisplayCell(imgURL, linkStyl, txt),
				urlDisplayCell(p.ProductURL, linkStyl, txt),
			}
			if err := sw.SetRow(cell, row, excelize.RowOpts{Height: 22}); err != nil {
				return 0, err
			}
			rowNum++
		}
	}
	if err := addStreamAutoFilterTable(sw, "tblProductImages", fmt.Sprintf("A2:G%d", max(3, rowNum-1))); err != nil {
		return 0, err
	}
	if err := sw.Flush(); err != nil {
		return 0, err
	}
	return rowNum - 3, nil
}

func writeCoordinatedSheet(f *excelize.File, products []domain.ProductRecord, sb styleBook, fc formulaCache) (int, error) {
	groups := []colGroup{
		{"1. Parent Product", 2, "1E3A8A"},
		{"2. Coordinated Item (Spec p.2)", 4, "6D28D9"},
		{"3. Pricing (JPY)", 5, "065F46"},
		{"4. Links & Rec Type", 3, "334155"},
	}
	headers := []string{
		"Parent Product ID", "Parent Product Name",
		"Coordinated Product ID", "Model Number", "Coordinated Product Name", "Color",
		"Currency", "Original Price (JPY)", "Sale Price (JPY)", "Price Ex-VAT (JPY)", "Discount %",
		"Image URL", "Product URL", "Rec Type",
	}
	widths := []float64{
		15, 42,
		18, 13, 42, 28,
		9, 16, 15, 15, 11,
		34, 40, 10,
	}
	sw, err := f.NewStreamWriter(sheetCoordinated)
	if err != nil {
		return 0, err
	}
	for i, w := range widths {
		if err := sw.SetColWidth(i+1, i+1, w); err != nil {
			return 0, err
		}
	}
	if err := sw.SetPanes(&excelize.Panes{Freeze: true, YSplit: 2, TopLeftCell: "A3", ActivePane: "bottomLeft"}); err != nil {
		return 0, err
	}
	if err := writeStreamGroupBanner(sw, groups, sb); err != nil {
		return 0, err
	}
	if err := sw.SetRow("A2", styledHeaderRow(headers, sb.header), excelize.RowOpts{Height: 28}); err != nil {
		return 0, err
	}

	rowNum := 3
	for _, p := range products {
		for _, c := range p.CoordinatedProducts {
			odd := (rowNum % 2) == 0
			txt, wrap, _, jpy, _, pct1, ctr := pickRowStyles(sb, odd)
			linkStyl := sb.evenLink
			if odd {
				linkStyl = sb.oddLink
			}
			sale := c.SalePriceJPY
			if sale == 0 {
				sale = c.OriginalPriceJPY
			}
			discPct := 0.0
			if c.OriginalPriceJPY > 0 {
				discPct = float64(sale-c.OriginalPriceJPY) / float64(c.OriginalPriceJPY)
			}
			fc.setFloat(sheetCoordinated, fmt.Sprintf("K%d", rowNum), discPct)
			cell, _ := excelize.CoordinatesToCellName(1, rowNum)
			row := []any{
				cCell(p.ProductID, ctr),
				cCell(safeCell(p.ProductName), wrap),
				cCell(c.ProductID, ctr),
				cCell(c.ModelNumber, ctr),
				cCell(safeCell(c.ProductName), wrap),
				cCell(safeCell(c.Color), wrap),
				cCell(c.Currency, ctr),
				cCell(c.OriginalPriceJPY, jpy),
				cCell(sale, jpy),
				cCell(c.PriceNoVatJPY, jpy),
				excelize.Cell{StyleID: pct1, Formula: fmt.Sprintf("IF(H%d>0,(I%d-H%d)/H%d,0)", rowNum, rowNum, rowNum, rowNum)},
				urlDisplayCell(c.ImageURL, linkStyl, txt),
				urlDisplayCell(c.ProductURL, linkStyl, txt),
				cCell(c.RecType, ctr),
			}
			h := estimateRowHeight(28, 96, max(
				wrappedLines(p.ProductName, 36),
				wrappedLines(c.ProductName, 36),
				wrappedLines(c.Color, 24),
			))
			if err := sw.SetRow(cell, row, excelize.RowOpts{Height: h}); err != nil {
				return 0, err
			}
			rowNum++
		}
	}
	if err := addStreamAutoFilterTable(sw, "tblCoordinated", fmt.Sprintf("A2:N%d", max(3, rowNum-1))); err != nil {
		return 0, err
	}
	if err := sw.Flush(); err != nil {
		return 0, err
	}
	return rowNum - 3, nil
}

func writeReviewsSheet(f *excelize.File, products []domain.ProductRecord, sb styleBook) (totalRows, uniqueCount int, err error) {
	groups := []colGroup{
		{"1. Product Link", 2, "1E3A8A"},
		{"2. Individual Review (Spec p.4–5)", 11, "B45309"},
		{"3. Product-Level Sub-Rating Context (/5)", 6, "475569"},
	}
	// Removed 4 empty per-review Fit/Length/Quality/Comfort columns (absent in customQuestions);
	// added Reviewed Color (useful for shared model_number colorways).
	headers := []string{
		"Product ID", "Product Name",
		"Review ID", "Reviewer ID", "Reviewed Color", "Date (Formatted)", "Submission Time (ISO)",
		"Locale", "Rating (/5)", "Recommended", "Review Title", "Review Description", "Helpful Votes",
		"Product Avg Fit (/5)", "Product Avg Size (/5)", "Product Avg Length (/5)",
		"Product Avg Width (/5)", "Product Avg Comfort (/5)", "Product Avg Quality (/5)",
	}
	widths := []float64{
		13, 32,
		13, 24, 30, 21, 31,
		9, 10, 12, 28, 56, 12,
		12, 12, 12, 12, 13, 12,
	}
	sw, err := f.NewStreamWriter(sheetReviews)
	if err != nil {
		return 0, 0, err
	}
	for i, w := range widths {
		if err := sw.SetColWidth(i+1, i+1, w); err != nil {
			return 0, 0, err
		}
	}
	if err := sw.SetPanes(&excelize.Panes{Freeze: true, YSplit: 2, TopLeftCell: "A3", ActivePane: "bottomLeft"}); err != nil {
		return 0, 0, err
	}
	if err := writeStreamGroupBanner(sw, groups, sb); err != nil {
		return 0, 0, err
	}
	if err := sw.SetRow("A2", styledHeaderRow(headers, sb.header), excelize.RowOpts{Height: 30}); err != nil {
		return 0, 0, err
	}

	seen := make(map[string]struct{}, 1024)
	rowNum := 3
	for _, p := range products {
		for _, r := range p.Reviews {
			if r.ReviewID != "" {
				seen[r.ReviewID] = struct{}{}
			}
			odd := (rowNum % 2) == 0
			_, wrap, num, _, dec1, _, ctr := pickRowStyles(sb, odd)
			var recVal any
			recStyle := ctr
			if r.IsRecommended != nil {
				recVal = *r.IsRecommended
				if *r.IsRecommended {
					recStyle = sb.badgeGreen
				} else {
					recStyle = sb.badgeRed
				}
			}
			cell, _ := excelize.CoordinatesToCellName(1, rowNum)
			row := []any{
				cCell(p.ProductID, ctr),
				cCell(safeCell(p.ProductName), wrap),
				cCell(r.ReviewID, ctr),
				cCell(safeCell(r.ReviewerID), wrap),
				cCell(safeCell(r.ReviewedColor), wrap),
				cCell(safeCell(r.FormattedDate), ctr),
				cCell(r.SubmissionTime, ctr),
				cCell(r.Locale, ctr),
				cCell(r.Rating, num),
				cCell(recVal, recStyle),
				cCell(safeCell(r.Title), wrap),
				cCell(safeCell(r.Text), wrap),
				cCell(r.HelpfulCount, num),
				cCell(optSubRating(p.ReviewSummary.FitRating), dec1),
				cCell(optSubRating(p.ReviewSummary.SizeRating), dec1),
				cCell(optSubRating(p.ReviewSummary.LengthRating), dec1),
				cCell(optSubRating(p.ReviewSummary.WidthRating), dec1),
				cCell(optSubRating(p.ReviewSummary.ComfortRating), dec1),
				cCell(optSubRating(p.ReviewSummary.QualityRating), dec1),
			}
			estLines := max(
				wrappedLines(r.Text, 48),
				wrappedLines(r.Title, 24),
				wrappedLines(p.ProductName, 26),
				wrappedLines(r.ReviewedColor, 26),
			)
			// Excel supports row heights up to 409pt; never clip long multi-paragraph Japanese reviews.
			if err := sw.SetRow(cell, row, excelize.RowOpts{Height: estimateRowHeight(24, 409, estLines)}); err != nil {
				return 0, 0, err
			}
			rowNum++
		}
	}
	if err := addStreamAutoFilterTable(sw, "tblReviews", fmt.Sprintf("A2:S%d", max(3, rowNum-1))); err != nil {
		return 0, 0, err
	}
	if err := sw.Flush(); err != nil {
		return 0, 0, err
	}
	return rowNum - 3, len(seen), nil
}

func writeAuditSheet(f *excelize.File, jobs []domain.CrawlJob, sb styleBook) (int, error) {
	groups := []colGroup{
		{"1. Job Identity", 2, "1E3A8A"},
		{"2. WAL State Machine", 3, "065F46"},
		{"3. Errors & Timestamp", 3, "475569"},
	}
	headers := []string{"Product ID", "Source Taxonomy", "Status", "Version", "Attempts", "Last Error Class", "Last Error", "Updated At (UTC)"}
	widths := []float64{13, 34, 22, 10, 10, 22, 42, 24}
	sw, err := f.NewStreamWriter(sheetAudit)
	if err != nil {
		return 0, err
	}
	for i, w := range widths {
		if err := sw.SetColWidth(i+1, i+1, w); err != nil {
			return 0, err
		}
	}
	if err := sw.SetPanes(&excelize.Panes{Freeze: true, YSplit: 2, TopLeftCell: "A3", ActivePane: "bottomLeft"}); err != nil {
		return 0, err
	}
	if err := writeStreamGroupBanner(sw, groups, sb); err != nil {
		return 0, err
	}
	if err := sw.SetRow("A2", styledHeaderRow(headers, sb.header), excelize.RowOpts{Height: 26}); err != nil {
		return 0, err
	}

	sorted := make([]domain.CrawlJob, len(jobs))
	copy(sorted, jobs)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ProductID < sorted[j].ProductID })

	for i, j := range sorted {
		odd := i%2 == 1
		txt, wrap, num, _, _, _, ctr := pickRowStyles(sb, odd)
		stStyle := sb.badgeAmber
		switch j.Status {
		case domain.StatusCompleted:
			stStyle = sb.badgeGreen
		case domain.StatusFailedPermanent, domain.StatusManualReview:
			stStyle = sb.badgeRed
		}
		cell, _ := excelize.CoordinatesToCellName(1, i+3)
		row := []any{
			cCell(j.ProductID, ctr),
			cCell(safeCell(j.SourceTaxonomy), txt),
			cCell(string(j.Status), stStyle),
			cCell(j.Version, num),
			cCell(j.Attempts, num),
			cCell(string(j.LastErrorClass), ctr),
			cCell(safeCell(j.LastError), wrap),
			cCell(j.UpdatedAt.UTC().Format(time.RFC3339), ctr),
		}
		if err := sw.SetRow(cell, row, excelize.RowOpts{Height: 19}); err != nil {
			return 0, err
		}
	}
	if err := addStreamAutoFilterTable(sw, "tblCrawlAudit", fmt.Sprintf("A2:H%d", max(3, len(sorted)+2))); err != nil {
		return 0, err
	}
	if err := sw.Flush(); err != nil {
		return 0, err
	}
	return len(sorted), nil
}

// addStreamAutoFilterTable attaches a structured Excel Table (with AutoFilter dropdowns)
// before StreamWriter.Flush(), preserving our custom fills and header styling.
func addStreamAutoFilterTable(sw *excelize.StreamWriter, name, rangeRef string) error {
	showHeader := true
	showRowStripes := false
	return sw.AddTable(&excelize.Table{
		Range:          rangeRef,
		Name:           name,
		StyleName:      "TableStyleLight1",
		ShowHeaderRow:  &showHeader,
		ShowRowStripes: &showRowStripes,
	})
}

// urlDisplayCell writes the plain URL text with link styling when valid https://; native OOXML
// <hyperlink> tags are attached afterward by attachNativeHyperlinksAndImages (supporting up to 2,079 chars).
func urlDisplayCell(rawURL string, linkStyle, textStyle int) excelize.Cell {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return excelize.Cell{StyleID: textStyle, Value: ""}
	}
	if isSafeHTTPSURL(u) {
		return excelize.Cell{StyleID: linkStyle, Value: safeCell(u)}
	}
	return excelize.Cell{StyleID: textStyle, Value: safeCell(u)}
}

func configurePrintLayout(f *excelize.File, sheet string, fitH int) error {
	orient := "landscape"
	fitW := 1
	fitToPage := true
	if err := f.SetPageLayout(sheet, &excelize.PageLayoutOptions{
		Orientation: &orient,
		FitToWidth:  &fitW,
		FitToHeight: &fitH,
	}); err != nil {
		return err
	}
	return f.SetSheetProps(sheet, &excelize.SheetPropsOptions{FitToPage: &fitToPage})
}

// wrappedLines estimates wrapped visual line count accounting for wide CJK glyphs (~2x width).
func wrappedLines(s string, charsPerLine int) int {
	if charsPerLine <= 0 || s == "" {
		return 1
	}
	total := 0
	for _, line := range strings.Split(s, "\n") {
		w := 0
		for _, r := range line {
			if r > 0x7F {
				w += 2
			} else {
				w++
			}
		}
		n := (w + charsPerLine - 1) / charsPerLine
		if n < 1 {
			n = 1
		}
		total += n
	}
	return max(1, total)
}

func estimateRowHeight(minH, maxH float64, lines int) float64 {
	h := float64(lines)*16.0 + 10
	if h < minH {
		return minH
	}
	if h > maxH {
		return maxH
	}
	return h
}

func pickRowStyles(sb styleBook, odd bool) (txt, wrap, num, jpy, dec1, pct1, ctr int) {
	if odd {
		return sb.oddText, sb.oddWrap, sb.oddInt, sb.oddJPY, sb.oddDec1, sb.oddPct1, sb.oddCenter
	}
	return sb.evenText, sb.evenWrap, sb.evenInt, sb.evenJPY, sb.evenDec1, sb.evenPct1, sb.evenCenter
}

func statusBadgeStyle(status string, sb styleBook) int {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "IN_STOCK":
		return sb.badgeGreen
	case "PREVIEW", "PRE_ORDER":
		return sb.badgeAmber
	default:
		return sb.badgeRed
	}
}

func cCell(v any, styleID int) excelize.Cell {
	return excelize.Cell{StyleID: styleID, Value: v}
}

func styledHeaderRow(vals []string, styleID int) []any {
	out := make([]any, len(vals))
	for i, v := range vals {
		out[i] = excelize.Cell{StyleID: styleID, Value: v}
	}
	return out
}

// sanitizeXMLAndLen strips XML 1.0 illegal control characters and bounds cell length
// to prevent Excel "corrupted content" repair warnings.
func sanitizeXMLAndLen(s string) string {
	var b strings.Builder
	b.Grow(min(len(s), maxExcelCellChars))
	for _, r := range s {
		if r == 0x09 || r == 0x0A || r == 0x0D || (r >= 0x20 && r <= 0xD7FF) || (r >= 0xE000 && r <= 0xFFFD) || (r >= 0x10000 && r <= 0x10FFFF) {
			b.WriteRune(r)
		}
	}
	out := b.String()
	u16 := utf16.Encode([]rune(out))
	if len(u16) > maxExcelCellChars {
		out = string(utf16.Decode(u16[:maxExcelCellChars])) + "...(truncated)"
	}
	return out
}

// safeCell neutralizes CSV/Excel formula injection (OWASP), including leading whitespace
// and LibreOffice pipe/DDE prefixes, and enforces XML/length hygiene.
func safeCell(v any) any {
	s, ok := v.(string)
	if !ok || s == "" {
		return v
	}
	s = sanitizeXMLAndLen(s)
	trimmed := strings.TrimLeft(s, " \t\r\n")
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@', '|':
			return "'" + s
		}
	}
	if len(s) > 0 && (s[0] == '\t' || s[0] == '\r' || s[0] == '\n') {
		return "'" + s
	}
	return s
}

func formatSizeChartCompact(tables []domain.SizeChartTable) string {
	if len(tables) == 0 {
		return ""
	}
	var parts []string
	for _, t := range tables {
		if t.SourceType != "garment-measurement" {
			continue
		}
		var rows []string
		for _, r := range t.Rows {
			rows = append(rows, fmt.Sprintf("%s(%s)", r.LabelSize, strings.Join(r.OrderedPairs, ", ")))
		}
		parts = append(parts, fmt.Sprintf("[実寸] %s", strings.Join(rows, "; ")))
	}
	if len(parts) == 0 {
		for _, t := range tables {
			var rows []string
			for _, r := range t.Rows {
				rows = append(rows, fmt.Sprintf("%s(%s)", r.LabelSize, strings.Join(r.OrderedPairs, ", ")))
			}
			parts = append(parts, fmt.Sprintf("[参考サイズ/%s] %s", t.SectionTitle, strings.Join(rows, "; ")))
		}
	}
	return strings.Join(parts, " || ")
}

func formatModelFit(fits []domain.ModelFit) string {
	if len(fits) == 0 {
		return ""
	}
	parts := make([]string, 0, len(fits))
	for _, mf := range fits {
		var kv []string
		if mf.ProductSize != "" {
			kv = append(kv, "size="+mf.ProductSize)
		}
		if mf.ModelHeight != "" {
			kv = append(kv, "height="+mf.ModelHeight)
		}
		if mf.ModelChest != "" {
			kv = append(kv, "chest="+mf.ModelChest)
		}
		if mf.ModelWaist != "" {
			kv = append(kv, "waist="+mf.ModelWaist)
		}
		parts = append(parts, strings.Join(kv, ", "))
	}
	return strings.Join(parts, " | ")
}

func firstNonEmpty(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(m[k]); v != "" {
			return v
		}
	}
	return ""
}

func optFloat(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

func optSubRating(sr *domain.SubRatingValue) any {
	if sr == nil {
		return nil
	}
	return sr.AverageRating
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func strPtr(s string) *string { return &s }

func boolPtr(b bool) *bool { return &b }
