package cmd

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"wombatt/internal/common"
	"wombatt/internal/modbus"
	"wombatt/internal/web"
)

type stubBMS struct{}

func (stubBMS) ReadInfo(context.Context, modbus.RegisterReader, uint8, time.Duration) (any, error) {
	return struct {
		Voltage uint16 `name:"Voltage"`
	}{Voltage: 530}, nil
}

func (stubBMS) ReadExtraInfo(context.Context, modbus.RegisterReader, uint8, time.Duration) (any, error) {
	return nil, nil
}

func (stubBMS) InfoInstance() any             { return struct{}{} }
func (stubBMS) DefaultProtocol(string) string { return modbus.RTUProtocol }

func TestMonitorBatteries_FullMQTTChannelDoesNotBlockWebUpdates(t *testing.T) {
	ch := make(chan *batteryInfo) // unbuffered: simulates full queue on offline MQTT broker
	srv := web.NewServer("", "/battery/")
	cmd := &MonitorBatteriesCmd{
		ID:          []uint{1, 2},
		Protocol:    modbus.RTUProtocol,
		BMSType:     "pace",
		ReadTimeout: 50 * time.Millisecond,
	}
	port := common.NewTestPort(bytes.NewReader(nil), io.Discard, common.SerialDevice)

	monitorBatteries(t.Context(), ch, srv, port, cmd, stubBMS{})

	for _, path := range []string{"/battery/1", "/battery/2"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s returned %d, want 200", path, rec.Code)
		}
	}
}

func TestAddDiscoveryConfig_StopsOnCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	sample := struct {
		A uint16 `name:"Field A"`
		B uint16 `name:"Field B"`
	}{}
	// nil client would panic if PublishDiscovery were called after cancellation.
	createDiscoveryConfig(ctx, nil, &MonitorBatteriesCmd{ID: []uint{1, 2}}, &sample)
}
