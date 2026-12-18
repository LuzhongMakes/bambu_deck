package printers

import "testing"

func TestControlPayloadsMatchPythonContract(t *testing.T) {
	tests := map[string]struct {
		section string
		command string
		mode    string
	}{
		"pause":     {section: "print", command: "pause"},
		"resume":    {section: "print", command: "resume"},
		"stop":      {section: "print", command: "stop"},
		"light-on":  {section: "system", command: "ledctrl", mode: "on"},
		"light-off": {section: "system", command: "ledctrl", mode: "off"},
	}
	for name, test := range tests {
		payload, err := ControlPayload(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		section := objectValue(payload[test.section])
		if section["sequence_id"] != "0" || section["command"] != test.command {
			t.Fatalf("%s: unexpected payload %#v", name, payload)
		}
		if test.mode != "" && section["led_mode"] != test.mode {
			t.Fatalf("%s: unexpected light mode %#v", name, payload)
		}
	}
	if _, err := ControlPayload("unknown"); err == nil {
		t.Fatal("unknown command must fail")
	}
}

func TestSpeedPayloadUsesSequenceZero(t *testing.T) {
	payload, err := SpeedPayload(4)
	if err != nil {
		t.Fatal(err)
	}
	printPayload := objectValue(payload["print"])
	if printPayload["sequence_id"] != "0" || printPayload["command"] != "print_speed" || printPayload["param"] != "4" {
		t.Fatalf("unexpected speed payload: %#v", payload)
	}
	if _, err := SpeedPayload(5); err == nil {
		t.Fatal("invalid speed must fail")
	}
}

func TestTemperaturePayloadUsesVerifiedFastGCodeContract(t *testing.T) {
	nozzle, err := TemperaturePayload("nozzle", 220)
	if err != nil {
		t.Fatal(err)
	}
	bed, err := TemperaturePayload("bed", 70)
	if err != nil {
		t.Fatal(err)
	}
	if value := objectValue(nozzle["print"]); value["sequence_id"] != "0" || value["command"] != "gcode_line" || value["param"] != "M104 S220\n" {
		t.Fatalf("unexpected nozzle payload: %#v", nozzle)
	}
	if value := objectValue(bed["print"]); value["sequence_id"] != "0" || value["command"] != "gcode_line" || value["param"] != "M140 S70\n" {
		t.Fatalf("unexpected bed payload: %#v", bed)
	}
	if _, err := TemperaturePayload("nozzle", 286); err == nil {
		t.Fatal("unsafe nozzle target must fail")
	}
	if _, err := TemperaturePayload("bed", 91); err == nil {
		t.Fatal("unsafe bed target must fail")
	}
}

func TestFastControlCommandClassification(t *testing.T) {
	for _, command := range []string{"light-on", "light-off", "pause", "resume", "start"} {
		if !FastControlCommand(command) {
			t.Fatalf("%s must use fast publish", command)
		}
	}
	for _, command := range []string{"stop", "speed"} {
		if FastControlCommand(command) {
			t.Fatalf("%s must wait for a report", command)
		}
	}
}
