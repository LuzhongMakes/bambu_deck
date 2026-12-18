package printers

import (
	"fmt"
	"strconv"
	"strings"
)

func ControlPayload(command string) (map[string]any, error) {
	switch strings.ToLower(strings.TrimSpace(command)) {
	case "pause":
		return map[string]any{"print": map[string]any{"sequence_id": "0", "command": "pause"}}, nil
	case "resume", "start":
		return map[string]any{"print": map[string]any{"sequence_id": "0", "command": "resume"}}, nil
	case "stop":
		return map[string]any{"print": map[string]any{"sequence_id": "0", "command": "stop"}}, nil
	case "light-on", "light-off":
		mode := "on"
		if strings.HasSuffix(strings.ToLower(strings.TrimSpace(command)), "off") {
			mode = "off"
		}
		return map[string]any{"system": map[string]any{
			"sequence_id": "0", "command": "ledctrl", "led_node": "chamber_light", "led_mode": mode,
			"led_on_time": 500, "led_off_time": 500, "loop_times": 0, "interval_time": 0,
		}}, nil
	default:
		return nil, fmt.Errorf("未知打印机命令: %s", command)
	}
}

func SpeedPayload(level int) (map[string]any, error) {
	if level < 1 || level > 4 {
		return nil, fmt.Errorf("速度档位必须是 1-4")
	}
	return map[string]any{"print": map[string]any{
		"sequence_id": "0", "command": "print_speed", "param": strconv.Itoa(level),
	}}, nil
}

func TemperaturePayload(kind string, temperature int) (map[string]any, error) {
	var line string
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "nozzle":
		if temperature < 0 || temperature > 285 {
			return nil, fmt.Errorf("喷嘴温度范围必须是 0-285°C")
		}
		line = fmt.Sprintf("M104 S%d", temperature)
	case "bed":
		if temperature < 0 || temperature > 90 {
			return nil, fmt.Errorf("热床温度范围必须是 0-90°C")
		}
		line = fmt.Sprintf("M140 S%d", temperature)
	default:
		return nil, fmt.Errorf("未知温度控制类型: %s", kind)
	}
	return map[string]any{"print": map[string]any{
		"sequence_id": "0", "command": "gcode_line", "param": line + "\n",
	}}, nil
}

func FanPayload(fan string, percent int) (map[string]any, error) {
	port := ""
	switch strings.ToLower(strings.TrimSpace(fan)) {
	case "part":
		port = "P1"
	case "aux":
		port = "P2"
	case "chamber":
		port = "P3"
	default:
		return nil, fmt.Errorf("风扇只能是 part、aux 或 chamber")
	}
	if percent < 0 || percent > 100 {
		return nil, fmt.Errorf("风扇速度范围必须是 0-100%%")
	}
	roundedPercent := int(float64(percent)/10.0+0.5) * 10
	pwm := int(float64(255*roundedPercent)/100.0 + 0.5)
	if pwm > 255 {
		pwm = 255
	}
	line := fmt.Sprintf("M106 %s S%d\n", port, pwm)
	return map[string]any{"print": map[string]any{
		"sequence_id": "0", "command": "gcode_line", "param": line,
	}}, nil
}

func AxisMovePayload(axis string, distance int) (map[string]any, error) {
	normalizedAxis := strings.ToUpper(strings.TrimSpace(axis))
	speed := 0
	switch normalizedAxis {
	case "X", "Y":
		speed = 3000
	case "Z":
		speed = 900
	default:
		return nil, fmt.Errorf("轴只能是 X、Y 或 Z")
	}
	if distance != -10 && distance != -1 && distance != 1 && distance != 10 {
		return nil, fmt.Errorf("移动距离只能是 -10、-1、1 或 10mm")
	}
	param := fmt.Sprintf("M211 S\nM211 X1 Y1 Z1\nM1002 push_ref_mode\nG91 \nG1 %s%d.0 F%d\nM1002 pop_ref_mode\nM211 R\n", normalizedAxis, distance, speed)
	return map[string]any{"print": map[string]any{"sequence_id": "0", "command": "gcode_line", "param": param}}, nil
}

func HomePayload() map[string]any {
	return map[string]any{"print": map[string]any{"sequence_id": "0", "command": "gcode_line", "param": "G28\n"}}
}

func FastControlCommand(command string) bool {
	switch strings.ToLower(strings.TrimSpace(command)) {
	case "light-on", "light-off", "pause", "resume", "start":
		return true
	default:
		return false
	}
}
