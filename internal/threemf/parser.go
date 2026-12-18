package threemf

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
)

type Inspection struct {
	Metadata           map[string]any
	Thumbnail          []byte
	ThumbnailMediaType string
}

var (
	plateGcodePattern = regexp.MustCompile(`(?i)(^|/)plate_(\d+)\.gcode$`)
	imageSuffixes     = []string{".png", ".jpg", ".jpeg"}
	metadataSuffixes  = []string{".config", ".json", ".xml", ".txt", ".ini"}
)

func Inspect(raw []byte) Inspection {
	result := Inspection{Metadata: emptyMetadata()}
	reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return result
	}
	plateGcode := findPlateGcode(reader.File)
	plateText := readZipText(reader.File, plateGcode)
	nozzleDiameter := any(nil)
	nozzleType := ""
	filaments := []any{}
	bedType := ""
	printerModel := printerModelPublic("", "")
	printTime := findPrintTime(plateText)
	filamentUsage := findFilamentUsage(plateText)

	for _, file := range reader.File {
		if !hasAnySuffix(file.Name, metadataSuffixes) {
			continue
		}
		text := readZipText(reader.File, file.Name)
		if text == "" {
			continue
		}
		if nozzleDiameter == nil {
			if value, ok := findNozzleDiameter(text); ok {
				nozzleDiameter = value
			}
		}
		if nozzleType == "" {
			nozzleType = findNozzleType(text)
		}
		if len(filaments) == 0 {
			filaments = findFilaments(text)
		}
		if bedType == "" {
			bedType = findBedType(text)
		}
		if !boolValue(printerModel["known"]) {
			printerModel = findPrinterModel(text)
		}
		if !boolValue(printTime["known"]) {
			printTime = findPrintTime(text)
		}
		if !boolValue(filamentUsage["known"]) {
			filamentUsage = findFilamentUsage(text)
		}
	}

	result.Metadata = map[string]any{
		"nozzle": map[string]any{
			"diameter":   nozzleDiameter,
			"type":       nozzleType,
			"type_label": nozzleTypeLabel(nozzleType),
			"known":      nozzleDiameter != nil,
		},
		"filaments":      filaments,
		"plate_gcode":    plateGcode,
		"bed_type":       bedType,
		"printer_model":  printerModel,
		"print_time":     printTime,
		"filament_usage": filamentUsage,
	}
	result.Thumbnail, result.ThumbnailMediaType = extractThumbnail(reader.File, plateGcode)
	return result
}

func ExtractThumbnail(raw []byte, plateGcode string) ([]byte, string) {
	reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, ""
	}
	return extractThumbnail(reader.File, strings.TrimSpace(plateGcode))
}

func emptyMetadata() map[string]any {
	return map[string]any{
		"nozzle":         map[string]any{"diameter": nil, "type": "", "type_label": "未知", "known": false},
		"filaments":      []any{},
		"plate_gcode":    "",
		"bed_type":       "",
		"printer_model":  printerModelPublic("", ""),
		"print_time":     printTimePublic(0, 0, "", ""),
		"filament_usage": filamentUsagePublic(0, 0, 0),
	}
}

func findPlateGcode(files []*zip.File) string {
	for _, file := range files {
		if strings.EqualFold(file.Name, "Metadata/plate_1.gcode") {
			return file.Name
		}
	}
	for _, file := range files {
		matches := plateGcodePattern.FindStringSubmatch(file.Name)
		if len(matches) > 2 && matches[2] == "1" {
			return file.Name
		}
	}
	for _, file := range files {
		lower := strings.ToLower(file.Name)
		if strings.HasSuffix(lower, ".gcode") && (strings.Contains(lower, "/plate_") || strings.HasPrefix(lower, "plate_")) {
			return file.Name
		}
	}
	return ""
}

func readZipText(files []*zip.File, name string) string {
	if name == "" {
		return ""
	}
	for _, file := range files {
		if file.Name != name {
			continue
		}
		handle, err := file.Open()
		if err != nil {
			return ""
		}
		data, err := io.ReadAll(io.LimitReader(handle, 64<<20))
		_ = handle.Close()
		if err != nil {
			return ""
		}
		return string(data)
	}
	return ""
}

var nozzleSetting = regexp.MustCompile(`(?im)(?:"nozzle_diameters?"\s*:\s*\[?\s*"?|^[ \t;]*nozzle_diameters?[ \t]*=[ \t]*|\bkey="nozzle_diameters?"\s+value=")([0-9]*\.?[0-9]+)`)

func findNozzleDiameter(text string) (float64, bool) {
	match := nozzleSetting.FindStringSubmatch(text)
	if len(match) == 2 {
		value, err := strconv.ParseFloat(match[1], 64)
		if err == nil && value >= 0.1 && value <= 2 {
			return math.Round(value*100) / 100, true
		}
	}
	return 0, false
}

func findNozzleType(text string) string {
	patterns := []string{
		`(?i)"nozzle_type"\s*:\s*"([^"]+)"`,
		`(?i)nozzle_type[^A-Za-z0-9_]{0,40}([A-Za-z0-9_ -]+)`,
	}
	for _, pattern := range patterns {
		match := regexp.MustCompile(pattern).FindStringSubmatch(text)
		if len(match) > 1 {
			return truncate(strings.Trim(strings.TrimSpace(match[1]), ",;"), 48)
		}
	}
	return ""
}

func findFilaments(text string) []any {
	types := findConfigValues(text, "filament_type")
	colors := findConfigValues(text, "filament_colour")
	if len(colors) == 0 {
		colors = findConfigValues(text, "filament_color")
	}
	presets := firstConfigValues(text, "filament_settings_id", "filament_preset", "filament_preset_name")
	brands := firstConfigValues(text, "filament_vendor", "filament_brand")
	result := []any{}
	for index, rawMaterial := range types {
		material := normalizeMaterial(rawMaterial)
		if material == "" {
			continue
		}
		preset := valueAt(presets, index)
		brand := valueAt(brands, index)
		nameParts := []string{}
		if brand != "" {
			nameParts = append(nameParts, brand)
		}
		if preset != "" {
			nameParts = append(nameParts, preset)
		}
		result = append(result, map[string]any{
			"index":  index,
			"type":   material,
			"label":  material,
			"color":  normalizeColor(valueAt(colors, index)),
			"name":   strings.Join(nameParts, " · "),
			"preset": preset,
			"brand":  brand,
		})
		if len(result) == 16 {
			break
		}
	}
	return result
}

func findPrinterModel(text string) map[string]any {
	for _, key := range []string{"printer_model", "printer_model_id", "printer_settings_id"} {
		values := findConfigValues(text, key)
		if len(values) > 0 {
			return printerModelPublic(values[0], key)
		}
	}
	match := regexp.MustCompile(`(?i)machine\s*:\s*([A-Za-z0-9_-]+)`).FindStringSubmatch(text)
	if len(match) > 1 {
		return printerModelPublic(match[1], "machine_start_gcode")
	}
	return printerModelPublic("", "")
}

func printerModelPublic(raw string, source string) map[string]any {
	raw = strings.TrimSpace(raw)
	model := normalizePrinterModel(raw)
	names := map[string]string{
		"P1S": "Bambu Lab P1S", "P1P": "Bambu Lab P1P", "X1C": "Bambu Lab X1 Carbon",
		"X1E": "Bambu Lab X1E", "A1": "Bambu Lab A1", "A1MINI": "Bambu Lab A1 mini",
	}
	name := names[model]
	if name == "" {
		name = raw
	}
	label := model
	if label == "" {
		label = raw
	}
	if label == "" {
		label = "未知机型"
	}
	return map[string]any{"raw": raw, "model": model, "name": name, "label": label, "known": model != "", "source": source}
}

func normalizePrinterModel(value string) string {
	key := strings.NewReplacer(" ", "", "-", "").Replace(strings.ToUpper(strings.TrimSpace(value)))
	aliases := []struct{ Pattern, Model string }{
		{"BAMBULABP1S", "P1S"}, {"BBLP1S", "P1S"}, {"C12", "P1S"}, {"P1S", "P1S"},
		{"BAMBULABP1P", "P1P"}, {"P1P", "P1P"}, {"BAMBULABX1C", "X1C"}, {"BAMBULABX1", "X1C"},
		{"X1C", "X1C"}, {"X1", "X1C"}, {"X1E", "X1E"}, {"A1MINI", "A1MINI"}, {"A1", "A1"},
	}
	for _, alias := range aliases {
		if key == alias.Pattern || strings.Contains(key, alias.Pattern) {
			return alias.Model
		}
	}
	return ""
}

func NormalizePrinterModel(value string) string {
	return normalizePrinterModel(value)
}

func findBedType(text string) string {
	for _, key := range []string{"curr_bed_type", "bed_type", "curr_plate_type", "plate_type"} {
		values := findConfigValues(text, key)
		if len(values) == 0 {
			continue
		}
		value := strings.TrimSpace(values[0])
		labels := map[string]string{
			"textured_plate": "纹理 PEI 板", "cool_plate": "冷板", "supertack plate": "冷打板",
			"supertack_plate": "冷打板", "eng_plate": "工程板", "hot_plate": "高温板",
			"smooth_pei_plate": "光面 PEI 板", "textured_pei_plate": "纹理 PEI 板",
		}
		if label := labels[strings.ToLower(value)]; label != "" {
			return label
		}
		return value
	}
	return ""
}

func findPrintTime(text string) map[string]any {
	modelLabel := ""
	totalLabel := ""
	line := regexp.MustCompile(`(?i)model\s+printing\s+time\s*:\s*([^;\r\n]+)(?:;\s*total\s+estimated\s+time\s*:\s*([^;\r\n]+))?`).FindStringSubmatch(text)
	if len(line) > 1 {
		modelLabel = strings.TrimSpace(line[1])
		if len(line) > 2 {
			totalLabel = strings.TrimSpace(line[2])
		}
	}
	if totalLabel == "" {
		match := regexp.MustCompile(`(?i)total\s+estimated\s+time\s*:\s*([^;\r\n]+)`).FindStringSubmatch(text)
		if len(match) > 1 {
			totalLabel = strings.TrimSpace(match[1])
		}
	}
	if modelLabel == "" {
		match := regexp.MustCompile(`(?i)(?:estimated|print(?:ing)?)\s+time\s*[:=]\s*([^;\r\n]+)`).FindStringSubmatch(text)
		if len(match) > 1 {
			modelLabel = strings.TrimSpace(match[1])
		}
	}
	return printTimePublic(durationSeconds(modelLabel), durationSeconds(totalLabel), modelLabel, totalLabel)
}

func durationSeconds(value string) int {
	text := strings.ToLower(strings.TrimSpace(value))
	if text == "" {
		return 0
	}
	if value, err := strconv.ParseFloat(text, 64); err == nil {
		return int(value)
	}
	colon := regexp.MustCompile(`^(?:(\d+):)?(\d{1,2}):(\d{1,2})$`).FindStringSubmatch(text)
	if len(colon) > 0 {
		hours, _ := strconv.Atoi(colon[1])
		minutes, _ := strconv.Atoi(colon[2])
		seconds, _ := strconv.Atoi(colon[3])
		return hours*3600 + minutes*60 + seconds
	}
	total := 0.0
	parts := regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(hours?|hrs?|h|minutes?|mins?|min|m|seconds?|secs?|sec|s|小时|分钟|分|秒)`).FindAllStringSubmatch(text, -1)
	for _, part := range parts {
		amount, _ := strconv.ParseFloat(part[1], 64)
		unit := strings.ToLower(part[2])
		switch {
		case strings.HasPrefix(unit, "h") || unit == "小时":
			total += amount * 3600
		case strings.HasPrefix(unit, "m") || unit == "分" || unit == "分钟":
			total += amount * 60
		default:
			total += amount
		}
	}
	return int(total)
}

func printTimePublic(modelSeconds int, totalSeconds int, modelFallback string, totalFallback string) map[string]any {
	return map[string]any{
		"model_seconds": modelSeconds,
		"total_seconds": totalSeconds,
		"model_label":   durationLabel(modelSeconds, modelFallback),
		"total_label":   durationLabel(totalSeconds, totalFallback),
		"known":         modelSeconds > 0 || totalSeconds > 0,
	}
}

func durationLabel(seconds int, fallback string) string {
	if seconds <= 0 {
		return strings.TrimSpace(fallback)
	}
	hours := seconds / 3600
	minutes := (seconds % 3600) / 60
	remain := seconds % 60
	parts := []string{}
	if hours > 0 {
		parts = append(parts, fmt.Sprintf("%d小时", hours))
	}
	if minutes > 0 {
		parts = append(parts, fmt.Sprintf("%d分", minutes))
	}
	if remain > 0 {
		parts = append(parts, fmt.Sprintf("%d秒", remain))
	}
	return strings.Join(parts, "")
}

func findFilamentUsage(text string) map[string]any {
	lengthMM := findMetricValue(text, []string{
		`(?i)total\s+filament\s+length\s*\[\s*mm\s*\]\s*[:=]\s*([0-9.]+)`,
		`(?i)filament\s+used\s*\[\s*mm\s*\]\s*[:=]\s*([0-9.]+)`,
	})
	weightG := findMetricValue(text, []string{
		`(?i)total\s+filament\s+weight\s*\[\s*g\s*\]\s*[:=]\s*([0-9.]+)`,
		`(?i)filament\s+used\s*\[\s*g\s*\]\s*[:=]\s*([0-9.]+)`,
	})
	volumeCM3 := 0.0
	match := regexp.MustCompile(`(?i)(?:total\s+)?filament\s+(?:volume|used)\s*\[\s*(cm\^?3|cm3|mm\^?3|mm3)\s*\]\s*[:=]\s*([0-9.]+)`).FindStringSubmatch(text)
	if len(match) > 2 {
		volumeCM3, _ = strconv.ParseFloat(match[2], 64)
		unit := strings.ToLower(match[1])
		if strings.HasPrefix(unit, "mm") || (strings.HasPrefix(unit, "cm") && volumeCM3 > 1000) {
			volumeCM3 /= 1000
		}
	}
	return filamentUsagePublic(lengthMM, volumeCM3, weightG)
}

func findMetricValue(text string, patterns []string) float64 {
	for _, pattern := range patterns {
		match := regexp.MustCompile(pattern).FindStringSubmatch(text)
		if len(match) > 1 {
			value, _ := strconv.ParseFloat(match[1], 64)
			return value
		}
	}
	return 0
}

func filamentUsagePublic(lengthMM float64, volumeCM3 float64, weightG float64) map[string]any {
	lengthM := lengthMM / 1000
	weightLabel := metricLabel(weightG, "g")
	lengthLabel := metricLabel(lengthM, "m")
	volumeLabel := metricLabel(volumeCM3, "cm3")
	summary := []string{}
	if weightLabel != "" {
		summary = append(summary, weightLabel)
	}
	if lengthLabel != "" {
		summary = append(summary, lengthLabel)
	}
	if len(summary) == 0 && volumeLabel != "" {
		summary = append(summary, volumeLabel)
	}
	return map[string]any{
		"length_mm": round2(lengthMM), "length_m": round2(lengthM), "volume_cm3": round2(volumeCM3), "weight_g": round2(weightG),
		"weight_label": weightLabel, "length_label": lengthLabel, "volume_label": volumeLabel,
		"summary_label": strings.Join(summary, " · "), "known": lengthMM != 0 || volumeCM3 != 0 || weightG != 0,
	}
}

func metricLabel(value float64, unit string) string {
	if value == 0 {
		return ""
	}
	return strconv.FormatFloat(round2(value), 'f', -1, 64) + unit
}

func findConfigValues(text string, key string) []string {
	escaped := regexp.QuoteMeta(key)
	patterns := []string{
		`(?i)"` + escaped + `"\s*:\s*\[([^\]]+)\]`,
		`(?i)"` + escaped + `"\s*:\s*"([^"]+)"`,
		`(?i)(?:key|name|option|metadata)\s*=\s*"` + escaped + `"[^>]{0,240}\bvalue\s*=\s*"([^"]+)"`,
		`(?i)\b` + escaped + `\b[^A-Za-z0-9]{0,120}([A-Za-z0-9_;,#% |/+().-]+)`,
	}
	for _, pattern := range patterns {
		matches := regexp.MustCompile(pattern).FindAllStringSubmatch(text, -1)
		values := []string{}
		for _, match := range matches {
			if len(match) > 1 {
				values = append(values, splitConfigValues(match[1])...)
			}
		}
		if len(values) > 0 {
			return values
		}
	}
	return []string{}
}

func splitConfigValues(value string) []string {
	clean := strings.NewReplacer(`"`, "", "[", "", "]", "").Replace(value)
	parts := regexp.MustCompile(`[,;|]`).Split(clean, -1)
	result := []string{}
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			result = append(result, part)
		}
	}
	return result
}

func firstConfigValues(text string, keys ...string) []string {
	for _, key := range keys {
		if values := findConfigValues(text, key); len(values) > 0 {
			return values
		}
	}
	return []string{}
}

func extractThumbnail(files []*zip.File, plateGcode string) ([]byte, string) {
	plateNumber := ""
	if match := plateGcodePattern.FindStringSubmatch(plateGcode); len(match) > 2 {
		plateNumber = match[2]
	}
	if plateNumber == "" {
		for _, file := range files {
			if match := plateGcodePattern.FindStringSubmatch(file.Name); len(match) > 2 {
				plateNumber = match[2]
				break
			}
		}
	}
	candidates := []string{}
	if plateNumber != "" {
		directories := []string{"Metadata", ""}
		if directory := path.Dir(plateGcode); directory != "." && directory != "" && !strings.EqualFold(directory, "Metadata") {
			directories = append([]string{directory}, directories...)
		}
		for _, directory := range directories {
			for _, stem := range []string{"plate_" + plateNumber, "plate_" + plateNumber + "_small", "top_" + plateNumber, "pick_" + plateNumber} {
				for _, suffix := range imageSuffixes {
					name := stem + suffix
					if directory != "" {
						name = directory + "/" + name
					}
					candidates = append(candidates, name)
				}
			}
		}
	}
	for _, file := range files {
		lower := strings.ToLower(file.Name)
		if imageMediaType(lower) != "" && (strings.Contains(lower, "thumbnail") || strings.Contains(lower, "plate") || strings.Contains(lower, "metadata")) {
			candidates = append(candidates, file.Name)
		}
	}
	for _, file := range files {
		if imageMediaType(file.Name) != "" {
			candidates = append(candidates, file.Name)
		}
	}
	seen := map[string]bool{}
	for _, candidate := range candidates {
		key := strings.ToLower(candidate)
		if seen[key] {
			continue
		}
		seen[key] = true
		for _, file := range files {
			if !strings.EqualFold(file.Name, candidate) {
				continue
			}
			handle, err := file.Open()
			if err != nil {
				break
			}
			data, err := io.ReadAll(io.LimitReader(handle, 32<<20))
			_ = handle.Close()
			if err == nil {
				return data, imageMediaType(file.Name)
			}
		}
	}
	return nil, ""
}

func imageMediaType(name string) string {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".png") {
		return "image/png"
	}
	if strings.HasSuffix(lower, ".jpg") || strings.HasSuffix(lower, ".jpeg") {
		return "image/jpeg"
	}
	return ""
}

func hasAnySuffix(name string, suffixes []string) bool {
	lower := strings.ToLower(name)
	for _, suffix := range suffixes {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	return false
}

func valueAt(values []string, index int) string {
	if index >= 0 && index < len(values) {
		return strings.TrimSpace(values[index])
	}
	if len(values) == 1 {
		return strings.TrimSpace(values[0])
	}
	return ""
}

func normalizeColor(value string) string {
	color := strings.TrimSpace(value)
	match := regexp.MustCompile(`(?i)^#?([0-9a-f]{6})(?:[0-9a-f]{2})?$`).FindStringSubmatch(color)
	if len(match) > 1 {
		return "#" + strings.ToUpper(match[1])
	}
	return color
}

func normalizeMaterial(value string) string {
	material := strings.ToUpper(strings.TrimSpace(value))
	if material == "POLYLACTIC ACID" {
		return "PLA"
	}
	return material
}

func nozzleTypeLabel(value string) string {
	labels := map[string]string{"hardened_steel": "硬化钢", "stainless_steel": "不锈钢", "stainless": "不锈钢", "steel": "钢"}
	if label := labels[strings.ToLower(strings.TrimSpace(value))]; label != "" {
		return label
	}
	if strings.TrimSpace(value) != "" {
		return value
	}
	return "未知"
}

func round2(value float64) float64 { return math.Round(value*100) / 100 }

func boolValue(value any) bool {
	result, _ := value.(bool)
	return result
}

func truncate(value string, max int) string {
	runes := []rune(value)
	if len(runes) > max {
		return string(runes[:max])
	}
	return value
}
