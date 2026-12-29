package adidas

import "strings"

var techDisplayMap = map[string]string{
	"heat_rdy":       "HEAT.RDY",
	"cold_rdy":       "COLD.RDY",
	"climacool":      "CLIMACOOL",
	"aeroready":      "AEROREADY",
	"climalite":      "CLIMALITE",
	"climachill":     "CLIMACHILL",
	"ortholite":      "OrthoLite",
	"lightstrikepro": "Lightstrike Pro",
	"formotion":      "FORMOTION",
	"boost":          "BOOST",
	"primeknit":      "Primeknit",
	"goretex":        "GORE-TEX",
	"gore_tex":       "GORE-TEX",
	"wind_rdy":       "WIND.RDY",
	"rain_rdy":       "RAIN.RDY",
}

var sportJPMap = map[string]string{
	"gym & training": "ジム・トレーニング",
	"training":       "トレーニング",
	"football":       "サッカー",
	"running":        "ランニング",
	"lifestyle":      "ライフスタイル",
	"basketball":     "バスケットボール",
	"baseball":       "野球・ベースボール",
	"golf":           "ゴルフ",
	"outdoor":        "アウトドア",
	"tennis":         "テニス",
	"swim":           "スイム",
	"yoga":           "ヨガ",
	"hiking":         "ハイキング",
	"motorsport":     "モータースポーツ",
}

var fitLabelJPMap = map[string]string{
	"too tight":  "タイト過ぎる",
	"too loose":  "緩すぎる",
	"too small":  "小さすぎる",
	"too large":  "大きすぎる",
	"runs small": "小さめ",
	"runs large": "大きめ",
}

// FormatTechLabel turns API-internal technology slugs (e.g. "heat_rdy") into clean brand labels.
func FormatTechLabel(raw string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return ""
	}
	if mapped, ok := techDisplayMap[strings.ToLower(clean)]; ok {
		return mapped
	}
	return clean
}

// FormatTechSlice normalizes a slice of technology slugs.
func FormatTechSlice(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if t := FormatTechLabel(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// FormatSportJP maps English API sport IDs to Japanese storefront tags while keeping originals when unknown.
func FormatSportJP(raw string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return ""
	}
	if mapped, ok := sportJPMap[strings.ToLower(clean)]; ok {
		return mapped
	}
	return clean
}

// FormatSportSlice maps a slice of sport IDs to Japanese tags.
func FormatSportSlice(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if t := FormatSportJP(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// BuildKeywords synthesizes a deduplicated, order-preserving comma-ready keyword list
// equivalent to the legacy PDP tag cloud (which was removed in the www.adidas.jp Next.js migration).
func BuildKeywords(groups ...[]string) []string {
	seen := make(map[string]struct{}, 16)
	out := make([]string, 0, 16)
	for _, grp := range groups {
		for _, raw := range grp {
			clean := strings.TrimSpace(raw)
			if clean == "" || clean == "-" || strings.EqualFold(clean, "hidden") || strings.EqualFold(clean, "none") {
				continue
			}
			// Normalize ALL-CAPS storefront enum "TRAINERS".
			if strings.EqualFold(clean, "TRAINERS") {
				clean = "Trainers"
			}
			key := strings.ToLower(clean)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, clean)
		}
	}
	// Avoid redundant "Trainers" when Japanese "スニーカー" is already present.
	if _, hasSneaker := seen["スニーカー"]; hasSneaker {
		filtered := out[:0]
		for _, kw := range out {
			if strings.EqualFold(kw, "Trainers") {
				continue
			}
			filtered = append(filtered, kw)
		}
		out = filtered
	}
	return out
}

// FormatSenseOfSize derives a concise, consistently Japanese fit description from the aggregate Fit rating.
func FormatSenseOfSize(avgFit float64, minLabel, maxLabel string) string {
	translate := func(lbl string) string {
		if jp, ok := fitLabelJPMap[strings.ToLower(strings.TrimSpace(lbl))]; ok {
			return jp
		}
		return strings.TrimSpace(lbl)
	}
	switch {
	case avgFit <= 0:
		return ""
	case avgFit < 2.3:
		if lbl := translate(minLabel); lbl != "" {
			return lbl + " (小さめ)"
		}
		return "小さめ"
	case avgFit <= 3.7:
		return "ちょうどいい (標準)"
	default:
		if lbl := translate(maxLabel); lbl != "" {
			return lbl + " (大きめ)"
		}
		return "大きめ"
	}
}
