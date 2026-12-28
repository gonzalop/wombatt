package bms

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"wombatt/internal/common"
	"wombatt/internal/modbus"
)

func TestBatteryInfo(t *testing.T) {
	tests := []struct {
		id       uint8
		resp     string // hex-encoded response
		isExtra  bool
		protocol string
		bmsType  string
		value    any
	}{
		{
			id:       2,
			resp:     "02034e14f600780d1a0d190d1b0d1b0d1a0d1b0d1a0d1b0d1a0d1b0d1a0d1a0d1a0d1b0d1a0d1a0019001b0018006100640064006100010000000000000000000b15752a00181818180000001003e800004e71",
			protocol: modbus.RTUProtocol,
			bmsType:  "EG4LLv2",
			value: &EG4BatteryInfo{
				Voltage:            5366,
				Current:            120,
				CellVoltages:       [16]uint16{3354, 3353, 3355, 3355, 3354, 3355, 3354, 3355, 3354, 3355, 3354, 3354, 3354, 3355, 3354, 3354},
				PCBTemp:            25,
				MaxTemp:            27,
				AvgTemp:            24,
				CapRemaining:       97,
				MaxChargingCurrent: 100,
				SOH:                100,
				SOC:                97,
				Status:             1,
				CycleCounts:        11,
				FullCapacity:       100000,
				Temp1:              24,
				Temp2:              24,
				Temp3:              24,
				Temp4:              24,
				CellNum:            16,
				DesignedCapacity:   1000,
				MaxVoltage:         3355,
				MinVoltage:         3353,
				MeanVoltage:        3354,
				MedianVoltage:      3354,
			},
		},
		{
			id:       2,
			resp:     "02032e4c46502d35312e325631303041682d56312e3000000000005a3032543034323032322d31302d32360000000000004818",
			isExtra:  true,
			protocol: modbus.RTUProtocol,
			bmsType:  "EG4LLv2",
			value: &EG4ModbusExtraBatteryInfo{
				// "LFP-51.2V100Ah-V1.0"
				// "Z02T04"
				// "2022-10-26"
				Model:           [24]byte{76, 70, 80, 45, 53, 49, 46, 50, 86, 49, 48, 48, 65, 104, 45, 86, 49, 46, 48, 0, 0, 0, 0, 0},
				FirmwareVersion: [6]byte{90, 48, 50, 84, 48, 52},
				Serial:          [16]byte{50, 48, 50, 50, 45, 49, 48, 45, 50, 54, 0, 0, 0, 0, 0, 0},
			},
		},
		// lifepowerv2 tests are the same as the EG4LLv2 tests except for their bmsType
		{
			id:       2,
			resp:     "02034e14f600780d1a0d190d1b0d1b0d1a0d1b0d1a0d1b0d1a0d1b0d1a0d1a0d1a0d1b0d1a0d1a0019001b0018006100640064006100010000000000000000000b15752a00181818180000001003e800004e71",
			protocol: modbus.RTUProtocol,
			bmsType:  "lifepowerv2",
			value: &EG4BatteryInfo{
				Voltage:            5366,
				Current:            120,
				CellVoltages:       [16]uint16{3354, 3353, 3355, 3355, 3354, 3355, 3354, 3355, 3354, 3355, 3354, 3354, 3354, 3355, 3354, 3354},
				PCBTemp:            25,
				MaxTemp:            27,
				AvgTemp:            24,
				CapRemaining:       97,
				MaxChargingCurrent: 100,
				SOH:                100,
				SOC:                97,
				Status:             1,
				CycleCounts:        11,
				FullCapacity:       100000,
				Temp1:              24,
				Temp2:              24,
				Temp3:              24,
				Temp4:              24,
				CellNum:            16,
				DesignedCapacity:   1000,
				MaxVoltage:         3355,
				MinVoltage:         3353,
				MeanVoltage:        3354,
				MedianVoltage:      3354,
			},
		},
		{
			id:       2,
			resp:     "02032e4c46502d35312e325631303041682d56312e3000000000005a3032543034323032322d31302d32360000000000004818",
			isExtra:  true,
			protocol: modbus.RTUProtocol,
			bmsType:  "lifepowerv2",
			value: &EG4ModbusExtraBatteryInfo{
				// "LFP-51.2V100Ah-V1.0"
				// "Z02T04"
				// "2022-10-26"
				Model:           [24]byte{76, 70, 80, 45, 53, 49, 46, 50, 86, 49, 48, 48, 65, 104, 45, 86, 49, 46, 48, 0, 0, 0, 0, 0},
				FirmwareVersion: [6]byte{90, 48, 50, 84, 48, 52},
				Serial:          [16]byte{50, 48, 50, 50, 45, 49, 48, 45, 50, 54, 0, 0, 0, 0, 0, 0},
			},
		},
		{
			id:       1,
			resp:     "7e32303031344130304130434130313031313030433534304338313043383130433832304338313043383130433831304338313043383230433832304338323043383230433832304338323043383230433745303430424344304243443042434430424344304244373042443730303030313346443030303032373130303030303046303030303030363430433832304335343030324530424344304243443030303030303135303030303030334330303030303030413030303030303144303030303030303030303030303030303030303230303144443330300d",
			protocol: modbus.Lifepower4Protocol,
			bmsType:  "lifepower4",
			value: &LFP4AnalogValueBatteryInfo{
				DataFlag:          1,
				NumberOfCells:     16,
				CellVoltages:      [16]uint16{3156, 3201, 3201, 3202, 3201, 3201, 3201, 3201, 3202, 3202, 3202, 3202, 3202, 3202, 3202, 3198},
				CellTemps:         [4]uint16{3021, 3021, 3021, 3021},
				EnvTemp:           3031,
				MOSFETTemp:        3031,
				PackVoltage:       5117,
				FullCapacity:      10000,
				UserDefined:       15,
				SOH:               100,
				MaxCellVoltage:    3202,
				MinCellVoltage:    3156,
				CellVoltageDiff:   46,
				MaxCellTemp:       3021,
				MinCellTemp:       3021,
				CumChargingCap:    21,
				CumDischargeCap:   60,
				CumChargingPower:  10,
				CumDischargePower: 29,
				CumChargingTimes:  2,
				CumDischargeTimes: 29,
			},
		},
		{
			id:       1,
			resp:     "7e323030313441303037303534303130313130303030303030303030303030303030303030303030303030303030303030303030343030303030303030303030303030303030393030303030303030303030313033303030303030303030303030454443340d",
			isExtra:  true,
			protocol: modbus.Lifepower4Protocol,
			bmsType:  "lifepower4",
			value: &LFP4AlarmInfo{
				DataFlag:               1,
				NumberOfCells:          16,
				UserDefined:            9,
				RemainingCapacityAlarm: 1,
				FETStatusCode:          3,
			},
		},
	}

	for tid, tt := range tests {
		rawResp, err := hex.DecodeString(tt.resp)
		if err != nil {
			t.Fatalf("malformed raw response string in test %d: %s", tid, tt.resp)
		}
		port := common.NewTestPort(bytes.NewReader(rawResp), io.Discard, 0)
		reader, err := modbus.Reader(port, tt.protocol, "")
		if reader == nil {
			t.Fatalf("no available reader: %v", err)
		}
		inst, err := Instance(tt.bmsType)
		if err != nil {
			t.Fatalf("error creating BMS instance: %v", err)
		}
		if inst == nil {
			t.Fatalf("invalid battery type with no instance")
		}
		if inst.DefaultProtocol("") != tt.protocol {
			t.Fatalf("wrong protocol (%d). got %v; want %v", tid, inst.DefaultProtocol(""), tt.protocol)
		}
		var bat any
		if !tt.isExtra {
			if reflect.TypeOf(inst.InfoInstance()) != reflect.TypeOf(tt.value) {
				t.Errorf("wrong instance type (%d). want %v; got %v", tid, reflect.TypeOf(bat), reflect.TypeOf(tt.value))
			}
			bat, err = inst.ReadInfo(t.Context(), reader, tt.id, 1*time.Second)
		} else {
			bat, err = inst.ReadExtraInfo(t.Context(), reader, tt.id, 1*time.Second)
		}
		if err != nil {
			t.Fatalf("error reading battery info (%d): %v", tid, err)
		}

		if !reflect.DeepEqual(bat, tt.value) {
			t.Errorf("structs not equal (%d). got %v; want %v", tid, bat, tt.value)
		}
	}
}

type blockingReader struct {
	modbus.RegisterReader
	started chan struct{}
	blockCh chan struct{}
}

func (b *blockingReader) ReadHoldingRegisters(_ uint8, _ uint16, _ uint8) ([]byte, error) {
	if b.started != nil {
		close(b.started)
	}
	if b.blockCh != nil {
		<-b.blockCh
	}
	return nil, nil
}

func TestReadWithTimeout_ContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	blockCh := make(chan struct{})
	defer close(blockCh)
	reader := &blockingReader{blockCh: blockCh}
	start := time.Now()
	_, err := readWithTimeout(ctx, reader, 5*time.Second, 1, 0, 10)
	duration := time.Since(start)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got: %v", err)
	}
	if duration >= 500*time.Millisecond {
		t.Fatalf("expected readWithTimeout to return immediately on context cancellation, took %v", duration)
	}
}

func TestReadWithTimeout_DoesNotDeadlockNextCall(t *testing.T) {
	started := make(chan struct{})
	blockCh := make(chan struct{})
	reader := &blockingReader{started: started, blockCh: blockCh}

	// Call 1 cancels once reader is actively blocked inside ReadHoldingRegisters,
	// leaving the worker goroutine holding readMu until blockCh is closed.
	ctx1, cancel1 := context.WithCancel(t.Context())
	defer cancel1()
	go func() {
		select {
		case <-started:
			cancel1()
		case <-ctx1.Done():
		}
	}()
	_, err := readWithTimeout(ctx1, reader, 2*time.Second, 1, 0, 10)
	if err == nil {
		t.Fatal("expected cancellation error on first call")
	}

	// Unblock Call 1 so it completes and releases readMu.
	close(blockCh)

	// Call 2 with a responsive reader must succeed and not be deadlocked.
	responsiveReader := &testReader{data: []byte{0x01, 0x02}}
	ctx2, cancel2 := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel2()

	data, err := readWithTimeout(ctx2, responsiveReader, 2*time.Second, 1, 0, 10)
	if err != nil {
		t.Fatalf("second call failed unexpectedly: %v", err)
	}
	if !bytes.Equal(data, []byte{0x01, 0x02}) {
		t.Fatalf("got data %v, want [1 2]", data)
	}
}

type testReader struct {
	modbus.RegisterReader
	data []byte
}

func (r *testReader) ReadHoldingRegisters(_ uint8, _ uint16, _ uint8) ([]byte, error) {
	return r.data, nil
}

type reopenOrderPort struct {
	*common.TestPort
	closeOnce sync.Once
	closed    chan struct{}
	gen       atomic.Int32
}

func (p *reopenOrderPort) Close() error {
	p.closeOnce.Do(func() { close(p.closed) })
	return nil
}

func (p *reopenOrderPort) ReopenWithBackoff(context.Context) error {
	p.gen.Add(1)
	return nil
}

type reopenOrderReader struct {
	modbus.RegisterReader
	entered     chan struct{}
	closed      <-chan struct{}
	port        *reopenOrderPort
	genAtFinish atomic.Int32
}

func (r *reopenOrderReader) ReadHoldingRegisters(_ uint8, _ uint16, _ uint8) ([]byte, error) {
	close(r.entered)
	<-r.closed
	r.genAtFinish.Store(r.port.gen.Load())
	return nil, io.EOF
}

func TestReopenPort_WaitsForTimedOutRead(t *testing.T) {
	port := &reopenOrderPort{
		TestPort: common.NewTestPort(bytes.NewReader(nil), io.Discard, common.SerialDevice),
		closed:   make(chan struct{}),
	}
	reader := &reopenOrderReader{
		entered: make(chan struct{}),
		closed:  port.closed,
		port:    port,
	}

	ctx1, cancel1 := context.WithCancel(t.Context())
	go func() {
		<-reader.entered
		cancel1()
	}()

	if _, err := readWithTimeout(ctx1, reader, time.Second, 1, 0, 1); err == nil {
		t.Fatal("expected canceled read error")
	}
	if err := ReopenPort(t.Context(), port); err != nil {
		t.Fatalf("ReopenPort returned error: %v", err)
	}
	if got := port.gen.Load(); got != 1 {
		t.Fatalf("expected port generation 1 after reopen, got %d", got)
	}
	if got := reader.genAtFinish.Load(); got != 0 {
		t.Fatalf("stale read observed reopened port generation %d, want 0", got)
	}
}
