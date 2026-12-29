package export

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type formulaCache map[string]map[string]string // sheetName -> cellRef -> numeric string

func newFormulaCache() formulaCache {
	return make(formulaCache)
}

func (fc formulaCache) setFloat(sheet, ref string, v float64) {
	if fc == nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return
	}
	if _, ok := fc[sheet]; !ok {
		fc[sheet] = make(map[string]string)
	}
	fc[sheet][ref] = strconv.FormatFloat(v, 'f', -1, 64)
}

func (fc formulaCache) setInt(sheet, ref string, v int) {
	if fc == nil {
		return
	}
	if _, ok := fc[sheet]; !ok {
		fc[sheet] = make(map[string]string)
	}
	fc[sheet][ref] = strconv.Itoa(v)
}

var (
	cellBlockRe   = regexp.MustCompile(`(?s)<c\b([^/>]*)>(.*?)</c>`)
	cellRefAttrRe = regexp.MustCompile(`\br="([A-Z]+[0-9]+)"`)
	cellStrTypeRe = regexp.MustCompile(`\s+t="str"`)
	formulaTagRe  = regexp.MustCompile(`(?s)(<f\b[^>]*>.*?</f>|<f\b[^/>]*/>)(?:\s*<v>.*?</v>)?`)
)

// injectCachedFormulaValues writes precomputed numeric <v> elements alongside live <f> formulas
// inside the saved OOXML package so headless readers (pandas, DuckDB, Polars, openpyxl data_only)
// read real numbers instead of NULL while Excel still recalculates on load (fullCalcOnLoad=true).
func injectCachedFormulaValues(xlsxPath string, cache formulaCache) error {
	if len(cache) == 0 {
		return nil
	}
	zr, err := zip.OpenReader(xlsxPath)
	if err != nil {
		return fmt.Errorf("open xlsx zip: %w", err)
	}
	zrClosed := false
	defer func() {
		if !zrClosed {
			_ = zr.Close()
		}
	}()

	sheetXMLPaths, err := mapSheetNamesToXML(&zr.Reader)
	if err != nil {
		return fmt.Errorf("map sheet xml paths: %w", err)
	}
	targets := make(map[string]map[string]string, len(cache))
	for name, cells := range cache {
		if len(cells) == 0 {
			continue
		}
		if xmlPath, ok := sheetXMLPaths[name]; ok {
			targets[xmlPath] = cells
		}
	}
	if len(targets) == 0 {
		return nil
	}

	dir := filepath.Dir(xlsxPath)
	tmpFile, err := os.CreateTemp(dir, ".tmp-fcache-*.xlsx")
	if err != nil {
		return fmt.Errorf("create temp fcache xlsx: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	zw := zip.NewWriter(tmpFile)
	for _, f := range zr.File {
		header := f.FileHeader
		w, err := zw.CreateHeader(&header)
		if err != nil {
			_ = zw.Close()
			_ = tmpFile.Close()
			return fmt.Errorf("create zip entry %s: %w", f.Name, err)
		}
		rc, err := f.Open()
		if err != nil {
			_ = zw.Close()
			_ = tmpFile.Close()
			return fmt.Errorf("read zip entry %s: %w", f.Name, err)
		}
		cellMap, needsPatch := targets[f.Name]
		if !needsPatch {
			_, err = io.Copy(w, rc)
			_ = rc.Close()
			if err != nil {
				_ = zw.Close()
				_ = tmpFile.Close()
				return fmt.Errorf("copy zip entry %s: %w", f.Name, err)
			}
			continue
		}
		raw, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			_ = zw.Close()
			_ = tmpFile.Close()
			return fmt.Errorf("buffer zip entry %s: %w", f.Name, err)
		}
		patched := patchWorksheetFormulaValues(raw, cellMap)
		if _, err := w.Write(patched); err != nil {
			_ = zw.Close()
			_ = tmpFile.Close()
			return fmt.Errorf("write patched %s: %w", f.Name, err)
		}
	}
	if err := zw.Close(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("close fcache zip: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("fsync fcache xlsx: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close fcache file: %w", err)
	}
	zrClosed = true
	_ = zr.Close()
	if err := os.Rename(tmpPath, xlsxPath); err != nil {
		return fmt.Errorf("replace xlsx with cached formulas: %w", err)
	}
	cleanup = false
	return nil
}

func patchWorksheetFormulaValues(raw []byte, cellMap map[string]string) []byte {
	return cellBlockRe.ReplaceAllFunc(raw, func(match []byte) []byte {
		sub := cellBlockRe.FindSubmatch(match)
		if len(sub) != 3 {
			return match
		}
		attrs := sub[1]
		body := sub[2]
		rm := cellRefAttrRe.FindSubmatch(attrs)
		if len(rm) != 2 {
			return match
		}
		val, ok := cellMap[string(rm[1])]
		if !ok || !bytes.Contains(body, []byte("<f")) {
			return match
		}
		// Numeric cached value: drop t="str" if excelize emitted it on a formula cell.
		newAttrs := cellStrTypeRe.ReplaceAll(attrs, nil)
		newBody := formulaTagRe.ReplaceAll(body, []byte("${1}<v>"+val+"</v>"))
		var buf bytes.Buffer
		buf.Grow(len(newAttrs) + len(newBody) + 8)
		buf.WriteString("<c")
		buf.Write(newAttrs)
		buf.WriteByte('>')
		buf.Write(newBody)
		buf.WriteString("</c>")
		return buf.Bytes()
	})
}

func mapSheetNamesToXML(zr *zip.Reader) (map[string]string, error) {
	readEntry := func(name string) ([]byte, error) {
		for _, f := range zr.File {
			if f.Name == name {
				rc, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer func() { _ = rc.Close() }()
				return io.ReadAll(rc)
			}
		}
		return nil, fmt.Errorf("missing %s", name)
	}
	wbRaw, err := readEntry("xl/workbook.xml")
	if err != nil {
		return nil, err
	}
	relsRaw, err := readEntry("xl/_rels/workbook.xml.rels")
	if err != nil {
		return nil, err
	}
	var rels struct {
		Items []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err := xml.Unmarshal(relsRaw, &rels); err != nil {
		return nil, err
	}
	idToTarget := make(map[string]string, len(rels.Items))
	for _, r := range rels.Items {
		t := strings.TrimPrefix(r.Target, "/")
		if !strings.HasPrefix(t, "xl/") {
			t = "xl/" + t
		}
		idToTarget[r.ID] = t
	}
	var wb struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
			RID  string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := xml.Unmarshal(wbRaw, &wb); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(wb.Sheets))
	for _, sh := range wb.Sheets {
		if target, ok := idToTarget[sh.RID]; ok {
			out[sh.Name] = target
		}
	}
	return out, nil
}
