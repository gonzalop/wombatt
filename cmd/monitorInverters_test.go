package cmd

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"wombatt/internal/bms"
	"wombatt/internal/common"
	"wombatt/internal/eg4_18kpv"
	"wombatt/internal/eg4_6000xp"
	"wombatt/internal/mqttha"
	"wombatt/internal/pi30"
	"wombatt/internal/solark"
	"wombatt/internal/web"
)

// Home Assistant only accepts these characters in discovery object ids.
var validObjectID = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func TestMQTTKeysAreValid(t *testing.T) {
	structs := map[string]any{
		"pi30 Q1":                    pi30.StructForCommand("Q1"),
		"pi30 QPIRI":                 pi30.StructForCommand("QPIRI"),
		"pi30 QPIGS":                 pi30.StructForCommand("QPIGS"),
		"pi30 QPIGS2":                pi30.StructForCommand("QPIGS2"),
		"pi30 QPGS1":                 pi30.StructForCommand("QPGS1"),
		"solark RealtimeData":        &solark.RealtimeData{},
		"solark IntrinsicAttributes": &solark.IntrinsicAttributes{},
		"eg4_18kpv RealtimeData":     &eg4_18kpv.RealtimeData{},
		"eg4_6000xp RealtimeData":    &eg4_6000xp.RealtimeData{},
	}
	for _, bmsType := range []string{bms.EG4LLv2BMS, bms.Lifepower4BMS, bms.PaceBMS} {
		b, err := bms.Instance(bmsType)
		if err != nil {
			t.Fatal(err)
		}
		structs["bms "+bmsType] = b.InfoInstance()
	}

	for desc, st := range structs {
		seen := map[string]string{}
		common.TraverseStruct(st, func(info map[string]string, _ any) {
			key := mqttha.Key(info["name"])
			if !validObjectID.MatchString(key) {
				t.Errorf("%s: field %q gives invalid MQTT key %q", desc, info["name"], key)
			}
			if prev, ok := seen[key]; ok {
				t.Errorf("%s: fields %q and %q share MQTT key %q", desc, prev, info["name"], key)
			}
			seen[key] = info["name"]
		})
	}
}

func TestGetMonitors(t *testing.T) {
	monitors, err := getMonitors([]string{"/dev/ttyS0,QPIGS: QPGS1:,eg4_1", "/dev/ttyUSB0,RealtimeData,sk,solark"})
	if err != nil {
		t.Fatal(err)
	}
	if len(monitors) != 2 {
		t.Fatalf("got %d monitors; want 2", len(monitors))
	}
	m := monitors[0]
	if m.Device != "/dev/ttyS0" || m.MQTTTag != "eg4_1" || m.InverterType != "pi30" {
		t.Errorf("got %+v", m)
	}
	if len(m.Commands) != 2 || m.Commands[0] != "QPIGS" || m.Commands[1] != "QPGS1" {
		t.Errorf("got commands %q; want [QPIGS QPGS1]", m.Commands)
	}
	if monitors[1].InverterType != "solark" {
		t.Errorf("got type %q; want solark", monitors[1].InverterType)
	}

	for _, bad := range []string{"/dev/ttyS0,QPIGS", "/dev/ttyS0,:,x", "/dev/ttyS0,QPIGS,x,unknown"} {
		if _, err := getMonitors([]string{bad}); err == nil {
			t.Errorf("getMonitors(%q) succeeded; want error", bad)
		}
	}
}

func TestCmdRunErrors(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		run  func() error
	}{
		{"monitor-inverters no monitors", func() error { return (&MonitorInvertersCmd{}).Run(ctx) }},
		{"monitor-inverters bad modbus id", func() error {
			return (&MonitorInvertersCmd{Monitors: []string{"/dev/null,Q1,x"}, ModbusID: 300}).Run(ctx)
		}},
		{"monitor-inverters bad parity", func() error {
			return (&MonitorInvertersCmd{Monitors: []string{"/dev/null,Q1,x"}, Parity: "X"}).Run(ctx)
		}},
		{"monitor-batteries no output", func() error { return (&MonitorBatteriesCmd{}).Run(ctx) }},
		{"monitor-batteries bad bms", func() error {
			return (&MonitorBatteriesCmd{WebServerAddress: "127.0.0.1:0", BMSType: "unknown"}).Run(ctx)
		}},
		{"inverter-query bad parity", func() error {
			return (&InverterQueryCmd{InverterType: "pi30", Parity: "X"}).Run(ctx)
		}},
		{"inverter-query bad device type", func() error {
			return (&InverterQueryCmd{InverterType: "pi30", Parity: "N", Address: []string{"/dev/null"}, DeviceType: "unknown"}).Run(ctx)
		}},
		{"modbus-read id 0", (&ModbusReadCmd{ID: 0}).Run},
		{"modbus-read count > 125", (&ModbusReadCmd{ID: 1, Count: 126}).Run},
		{"modbus-read both -o and -O", (&ModbusReadCmd{ID: 1, Count: 1, OutputFormat: "u16", OutputFormatFile: "f"}).Run},
		{"battery-info bad bms", func() error { return (&BatteryInfoCmd{BMSType: "unknown"}).Run(ctx) }},
		{"forward bad device type", func() error {
			return (&ForwardCmd{Controller: "/dev/null", Subordinate: "/dev/null", DeviceType: "unknown"}).Run(ctx)
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.run(); err == nil {
				t.Fatalf("expected error, got nil")
			}
		})
	}
}

func TestValidateResponses(t *testing.T) {
	existingErr := errors.New("read failed")
	tests := []struct {
		name     string
		resp     any
		initErr  error
		wantNil  bool
		wantErr  bool
		wantSame error
	}{
		{
			name:    "valid QPIGS kept",
			resp:    &pi30.QPIGSResponse{GridVoltage: 120.0, GridFrequency: 60.0},
			wantNil: false,
			wantErr: false,
		},
		{
			name:    "invalid zero QPIGS cleared",
			resp:    &pi30.QPIGSResponse{},
			wantNil: true,
			wantErr: true,
		},
		{
			name:     "invalid QPIGS preserves existing error",
			resp:     &pi30.QPIGSResponse{},
			initErr:  existingErr,
			wantNil:  true,
			wantErr:  true,
			wantSame: existingErr,
		},
		{
			name:    "typed-nil QPIGS cleared without panic",
			resp:    (*pi30.QPIGSResponse)(nil),
			wantNil: true,
			wantErr: true,
		},
		{
			name:    "non-checker response kept",
			resp:    &pi30.Q1Response{},
			wantNil: false,
			wantErr: false,
		},
		{
			name:     "untyped nil kept",
			resp:     nil,
			initErr:  existingErr,
			wantNil:  true,
			wantErr:  true,
			wantSame: existingErr,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := &inverterMonitor{Commands: []string{"QPIGS"}}
			r := &cmdResponse{Responses: []any{tc.resp}, Errors: []error{tc.initErr}, monitor: m}
			r.ValidateResponses()
			if (r.Responses[0] == nil) != tc.wantNil {
				t.Errorf("response = %v, wantNil = %v", r.Responses[0], tc.wantNil)
			}
			if (r.Errors[0] != nil) != tc.wantErr {
				t.Errorf("error = %v, wantErr = %v", r.Errors[0], tc.wantErr)
			}
			if tc.wantSame != nil && !errors.Is(r.Errors[0], tc.wantSame) {
				t.Errorf("error = %v, want %v", r.Errors[0], tc.wantSame)
			}
		})
	}
}

func TestRunInverterMonitorOpenFailureClearsStaleData(t *testing.T) {
	// Grab an unused TCP port so OpenPort fails immediately.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	srv := web.NewServer("", "/inverter/")
	m := &inverterMonitor{
		Device:       addr,
		Commands:     []string{"QPIGS"},
		MQTTTag:      "inv1",
		InverterType: "pi30",
		webServer:    srv,
	}
	srv.Publish("1/QPIGS", &pi30.QPIGSResponse{GridVoltage: 120.0, GridFrequency: 60.0})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd := &MonitorInvertersCmd{
		DeviceType:   "tcp",
		ReadTimeout:  100 * time.Millisecond,
		PollInterval: 5 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- runInverterMonitor(ctx, cmd, nil, []*inverterMonitor{m})
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/inverter/1/QPIGS", nil))
		if rec.Code == http.StatusNotFound {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("stale web entry was not cleared; last status = %d", rec.Code)
		}
		time.Sleep(5 * time.Millisecond)
	}

	cancel()
	if err := <-errCh; err != nil {
		t.Fatalf("runInverterMonitor returned %v, want nil", err)
	}
}
