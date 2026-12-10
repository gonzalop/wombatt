package mqttha

import "testing"

func TestKey(t *testing.T) {
	tests := []struct {
		name, want string
	}{
		{"battery_voltage", "battery_voltage"},
		{"GPIO13", "GPIO13"},
		{"PV1 Voltage", "PV1_Voltage"},
		{"DC/DC Transformer Temperature", "DC_DC_Transformer_Temperature"},
		{"Grid External Limiter 1 Power (CT1)", "Grid_External_Limiter_1_Power_CT1"},
	}
	for _, tt := range tests {
		if got := Key(tt.name); got != tt.want {
			t.Errorf("Key(%q) = %q; want %q", tt.name, got, tt.want)
		}
	}
}

func TestDiscoveryConfig(t *testing.T) {
	info := map[string]string{"name": "PV1 Voltage", "unit": "V", "precision": "1"}
	config := DiscoveryConfig(info, "ha/sensor/x_info/state", "x_PV1_Voltage", nil)
	checks := map[string]any{
		"name":                        "PV1 Voltage",
		"value_template":              "{{ value_json['PV1 Voltage'] }}",
		"unique_id":                   "x_PV1_Voltage",
		"default_entity_id":           "sensor.x_pv1_voltage",
		"unit_of_measurement":         "V",
		"suggested_display_precision": 1,
	}
	for k, want := range checks {
		if config[k] != want {
			t.Errorf("config[%q] = %v; want %v", k, config[k], want)
		}
	}

	quoted := DiscoveryConfig(map[string]string{"name": "Today's Export Energy to Grid"}, "ha/sensor/x_info/state", "x_today", nil)
	wantTpl := `{{ value_json['Today\'s Export Energy to Grid'] }}`
	if quoted["value_template"] != wantTpl {
		t.Errorf("value_template = %q; want %q", quoted["value_template"], wantTpl)
	}
}

func TestCompactMap(t *testing.T) {
	in := map[string]any{
		"name":                "Battery Voltage",
		"state_topic":         "ha/sensor/x/state",
		"unit_of_measurement": "V",
		"device": map[string]any{
			"identifiers": []string{"dev1"},
			"model":       "EG4",
			"name":        "Inverter",
		},
	}

	got := compactMap(in)
	if got["name"] != "Battery Voltage" {
		t.Errorf("name = %v; want Battery Voltage", got["name"])
	}
	if got["stat_t"] != "ha/sensor/x/state" {
		t.Errorf("stat_t = %v; want ha/sensor/x/state", got["stat_t"])
	}
	if got["unit_of_meas"] != "V" {
		t.Errorf("unit_of_meas = %v; want V", got["unit_of_meas"])
	}

	dev, ok := got["dev"].(map[string]any)
	if !ok {
		t.Fatalf("dev = %T; want map[string]any", got["dev"])
	}
	if dev["mdl"] != "EG4" || dev["name"] != "Inverter" {
		t.Errorf("dev = %v; want mdl=EG4, name=Inverter", dev)
	}
	if _, ok := dev["ids"]; !ok {
		t.Errorf("dev missing compacted key 'ids': %v", dev)
	}
}
