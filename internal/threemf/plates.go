package threemf

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var member = regexp.MustCompile("(?i)^metadata/(plate|pick|top)_([0-9]+)(_small)?[.](gcode|json|png|jpe?g)$")
var movement = regexp.MustCompile(`(?i)^[ \t]*(?:N[0-9]+ +)?G0?[123](?:[ \t]|[XYZFEIJ])`)
var extrusion = regexp.MustCompile(`(?i)E\+?(?:[0-9]*[1-9][0-9]*(?:\.[0-9]*)?|[0-9]*\.[0-9]*[1-9][0-9]*)`)

// Read through EOF for ZIP checksum verification, keeping just the header and footer.
func inspectToolpath(file *zip.File) (string, bool) {
	r, err := file.Open()
	if err != nil {
		return "", false
	}
	defer r.Close()
	const window = 256 << 10
	head, tail := make([]byte, 0, window), make([]byte, 0, 2*window)
	scan := bufio.NewScanner(r)
	scan.Buffer(make([]byte, 64<<10), 2<<20)
	valid := false
	for scan.Scan() {
		line := scan.Bytes()
		if !valid && movement.Match(line) {
			cmd, _, _ := bytes.Cut(line, []byte(";"))
			valid = bytes.ContainsAny(cmd, "XxYy") && extrusion.Match(cmd)
		}
		if len(head) < window {
			head = append(head, line...)
			head = append(head, '\n')
		} else {
			tail = append(tail, line...)
			tail = append(tail, '\n')
			if len(tail) > 2*window {
				tail = append(tail[:0], tail[len(tail)-window:]...)
			}
		}
	}
	if scan.Err() != nil {
		return "", false
	}
	return string(head) + string(tail), valid
}

func containsMesh(f *zip.File) bool {
	r, err := f.Open()
	if err != nil {
		return false
	}
	defer r.Close()
	prefix, _ := io.ReadAll(io.LimitReader(r, 256<<10))
	return bytes.Contains(prefix, []byte("<vertex ")) || bytes.Contains(prefix, []byte(":vertex "))
}

type plateXML struct {
	Meta []struct {
		Key   string `xml:"key,attr"`
		Value string `xml:"value,attr"`
	} `xml:"metadata"`
	Material []struct {
		Type   string  `xml:"type,attr"`
		Color  string  `xml:"color,attr"`
		ID     string  `xml:"id,attr"`
		Weight float64 `xml:"used_g,attr"`
	} `xml:"filament"`
	Instances []struct{} `xml:"model_instance"`
}
type plateSource struct {
	code, image  *zip.File
	rank         int
	duplicate    bool
	model, slice map[string]string
	name         string
	count        int
	materials    []any
	grams        float64
	indices      []int
	bed          string
	meta         string
}

func readMember(f *zip.File, max int64) []byte {
	if f == nil || f.UncompressedSize64 > uint64(max) {
		return nil
	}
	r, err := f.Open()
	if err != nil {
		return nil
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil || int64(len(data)) > max {
		return nil
	}
	return data
}

func PlateImage(raw []byte, name string) ([]byte, string) {
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || name == "" {
		return nil, ""
	}
	for _, f := range z.File {
		if f.Name == name && imageMediaType(name) != "" {
			return readMember(f, 16<<20), imageMediaType(name)
		}
	}
	return nil, ""
}

// Join by explicit plate identifiers. A missing plate must never inherit an adjacent plate's toolpath or thumbnail.
func Plates(raw []byte) ([]map[string]any, error) {
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, fmt.Errorf("无法解析 3MF 文件")
	}
	byID := map[int]*plateSource{}
	get := func(id int) *plateSource {
		if byID[id] == nil {
			byID[id] = &plateSource{rank: 100}
		}
		return byID[id]
	}
	project := ""
	mesh := false
	var size uint64
	for _, f := range z.File {
		lower := strings.ToLower(f.Name)
		if !mesh && strings.HasSuffix(lower, ".model") && strings.HasPrefix(lower, "3d/") && f.UncompressedSize64 > 0 {
			mesh = containsMesh(f)
		}
		switch lower {
		case "metadata/project_settings.config":
			project = string(readMember(f, 8<<20))
		case "metadata/model_settings.config", "metadata/slice_info.config":
			var doc struct {
				Plates []plateXML `xml:"plate"`
			}
			if xml.Unmarshal(readMember(f, 16<<20), &doc) != nil {
				continue
			}
			for pos, p := range doc.Plates {
				attrs := map[string]string{}
				for _, m := range p.Meta {
					attrs[m.Key] = m.Value
				}
				id, _ := strconv.Atoi(attrs["plater_id"])
				if id <= 0 {
					id, _ = strconv.Atoi(attrs["plate_id"])
				}
				if id <= 0 {
					id = pos + 1
				}
				a := get(id)
				if lower == "metadata/model_settings.config" {
					a.model = attrs
					a.count = len(p.Instances)
					a.name = attrs["plater_name"]
					if a.name == "" {
						a.name = attrs["plate_name"]
					}
				} else {
					a.slice = attrs
				}
				for _, fil := range p.Material {
					if fil.Type != "" {
						n, _ := strconv.Atoi(fil.ID)
						a.materials = append(a.materials, map[string]any{"index": max(0, n-1), "type": fil.Type, "label": fil.Type, "color": normalizeColor(fil.Color)})
						a.grams += fil.Weight
					}
				}
			}
		}
		m := member.FindStringSubmatch(lower)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[2])
		if n < 1 {
			continue
		}
		a := get(n)
		switch m[4] {
		case "gcode":
			if m[1] != "plate" || m[3] != "" {
				continue
			}
			a.duplicate = a.code != nil
			a.code = f
			size += f.UncompressedSize64
		case "json":
			var j struct {
				Indices []int  `json:"filament_ids"`
				Bed     string `json:"bed_type"`
			}
			body := readMember(f, 2<<20)
			if json.Unmarshal(body, &j) == nil {
				a.meta = string(body)
				a.indices = j.Indices
				a.bed = j.Bed
			}
		default:
			rank := map[string]int{"plate": 0, "top": 2, "pick": 4}[m[1]]
			if m[3] != "" {
				rank++
			}
			if rank < a.rank {
				a.rank = rank
				a.image = f
			}
		}
	}
	if len(byID) > 256 || size > 2<<30 {
		return nil, fmt.Errorf("打印盘数量或切片体积超过解析上限")
	}
	if len(byID) == 0 && mesh {
		get(1)
	}
	ids := []int{}
	for n := range byID {
		ids = append(ids, n)
	}
	sort.Ints(ids)
	out := []map[string]any{}
	for _, id := range ids {
		a := byID[id]
		code := ""
		reason := "未切片，请先在切片工作台完成切片"
		path := ""
		image := ""
		if a.image != nil {
			image = a.image.Name
		}
		if a.code != nil {
			var ok bool
			code, ok = inspectToolpath(a.code)
			reason = "切片文件损坏或缺少挤出指令"
			if !a.duplicate && ok {
				path = a.code.Name
				reason = ""
			}
		}
		if len(code) > 512<<10 {
			code = code[:256<<10] + "\n" + code[len(code)-(256<<10):]
		}
		model := printerModelPublic("", "")
		var nozzle float64
		bed := a.bed
		fil := a.materials
		timeInfo := findPrintTime(code)
		usage := findFilamentUsage(code)
		params := map[string]string{}
		slice, _ := json.Marshal(a.slice)
		conf, _ := json.Marshal(a.model)
		for _, text := range []string{code, a.meta, string(slice), string(conf), project} {
			if text == "" {
				continue
			}
			target := findPrinterModel(text)
			if boolValue(target["known"]) {
				if boolValue(model["known"]) && target["model"] != model["model"] && path != "" {
					reason = "目标机型配置冲突"
				} else {
					model = target
				}
			}
			if d, ok := findNozzleDiameter(text); ok {
				if nozzle > 0 && nozzle != d && path != "" {
					reason = "喷嘴直径配置冲突"
				} else {
					nozzle = d
				}
			}
			if bed == "" {
				bed = findBedType(text)
			}
			if len(fil) == 0 {
				fil = findFilaments(text)
				if len(a.indices) > 0 && len(fil) > 0 {
					var subset []any
					for _, k := range a.indices {
						if k >= 0 && k < len(fil) {
							subset = append(subset, fil[k])
						}
					}
					if len(subset) == len(a.indices) {
						fil = subset
					} else if len(fil) == len(a.indices) {
						for pos, k := range a.indices {
							fil[pos].(map[string]any)["index"] = k
						}
					}
				}
			}
			for _, key := range []string{"layer_height", "initial_layer_print_height", "sparse_infill_density", "wall_loops", "enable_support", "support_type", "printer_settings_id", "total_layer_count"} {
				if params[key] == "" {
					if v := findConfigValues(text, key); len(v) > 0 {
						params[key] = v[0]
					}
				}
			}
		}
		if _, err := strconv.Atoi(params["total_layer_count"]); err != nil {
			delete(params, "total_layer_count")
		}
		if !boolValue(timeInfo["known"]) {
			if sec, _ := strconv.Atoi(a.slice["prediction"]); sec > 0 {
				timeInfo = printTimePublic(0, sec, "", "")
			}
		}
		if !boolValue(usage["known"]) && a.grams > 0 {
			usage = filamentUsagePublic(0, 0, a.grams)
		}
		if reason == "" && (!boolValue(model["known"]) || nozzle <= 0) {
			reason = "缺少目标机型或喷嘴直径，请重新切片"
		}
		if fil == nil {
			fil = []any{}
		}
		out = append(out, map[string]any{"index": id, "name": a.name, "thumbnail": image, "plate_gcode": path, "printable": reason == "", "reason": reason, "has_mesh": mesh && (a.count > 0 || len(ids) == 1), "object_count": a.count, "printer_model": model, "bed_type": bed, "nozzle": map[string]any{"known": nozzle > 0, "diameter": nozzle}, "filaments": fil, "print_time": timeInfo, "filament_usage": usage, "parameters": params})
	}
	return out, nil
}
