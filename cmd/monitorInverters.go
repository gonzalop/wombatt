package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"wombatt/internal/common"
	"wombatt/internal/mqttha"
	"wombatt/internal/pi30"
	"wombatt/internal/web"

	"go.bug.st/serial"
)

// MonitorInvertersCmd holds the flags for the monitor-inverters command.
type MonitorInvertersCmd struct {
	MQTTFlags `embed:""`

	BaudRate     uint          `short:"B" default:"2400" help:"Baud rate for serial ports"`
	DataBits     int           `help:"Number of data bits for serial port" default:"8"`
	StopBits     int           `help:"Number of stop bits for serial port" default:"1"`
	Parity       string        `help:"Parity for serial port (N, E, O)" default:"N"`
	PollInterval time.Duration `short:"P" default:"10s" help:"Time to wait between polling cycles"`
	ReadTimeout  time.Duration `short:"t" default:"5s" help:"Timeout when reading from devices"`

	Monitors []string `arg:"" required:"" help:"<device>,<command1[:command2:command3...]>,<mqtt_prefix>[,<inverter_type>]. E.g. /dev/ttyS0,QPIRI:QPGS1,eg4_1,pi30 or /dev/ttyUSB0,RealtimeData:IntrinsicAttributes,solark_1,solark or /dev/ttyUSB0,RealtimeData,eg4_18kpv_1,eg4_18kpv or /dev/ttyUSB0,RealtimeData,eg4_6000xp_1,eg4_6000xp. Valid solark commands are RealtimeData and IntrinsicAttributes. Valid eg4_18kpv/eg4_6000xp commands are RealtimeData."`

	WebServerAddress string `short:"w" help:"Address to use for serving HTTP. <IP>:<Port>, i.e., 127.0.0.1:8080"`

	DeviceType string `short:"T" default:"serial" enum:"${device_types}" help:"One of ${device_types}"`
	Protocol   string `short:"R" default:"auto" enum:"ModbusRTU,ModbusTCP,auto" help:"Modbus protocol (auto, ModbusRTU, ModbusTCP)"`
	ModbusID   int    `short:"i" default:"1" help:"Modbus slave ID (only used for solark, eg4_18kpv, and eg4_6000xp inverters)"`
}

// Run executes the monitor-inverters command.
func (cmd *MonitorInvertersCmd) Run(ctx context.Context) error {
	if len(cmd.Monitors) == 0 {
		return fmt.Errorf("missing inverter ports")
	}
	if cmd.ModbusID < 0 || cmd.ModbusID > 255 {
		return fmt.Errorf("invalid modbus ID: %d", cmd.ModbusID)
	}
	mode, err := common.NewSerialMode(int(cmd.BaudRate), cmd.DataBits, cmd.StopBits, cmd.Parity)
	if err != nil {
		return err
	}

	monitors, err := getMonitors(cmd.Monitors)
	if err != nil {
		return err
	}
	var client *mqttha.Client
	if cmd.MQTTBroker != "" {
		var err error
		client, err = mqttha.Connect(cmd.MQTTBroker, cmd.MQTTUser, cmd.MQTTPassword)
		if err != nil {
			return fmt.Errorf("error connecting to MQTT broker at %s: %w", cmd.MQTTBroker, err)
		}
		defer client.Disconnect(250 * time.Millisecond)
	}
	var webServer *web.Server
	if len(cmd.WebServerAddress) > 0 {
		webServer = web.NewServer(cmd.WebServerAddress, "/inverter/")
		if err := webServer.Start(); err != nil {
			return err
		}
		defer func() {
			slog.Info("shutting down web server...")
			sdCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = webServer.Shutdown(sdCtx)
		}()
	}
	for _, m := range monitors {
		m.client = client
		m.webServer = webServer
	}
	return runInverterMonitor(ctx, cmd, mode, monitors)
}

type inverterMonitor struct {
	Device       string
	Commands     []string
	MQTTTag      string
	InverterType string // New field to differentiate inverter types

	client    *mqttha.Client
	webServer *web.Server
}

func runInverterMonitor(ctx context.Context, cmd *MonitorInvertersCmd, mode *serial.Mode, monitors []*inverterMonitor) error {
	var wg sync.WaitGroup
	if monitors[0].client != nil {
		invertersDiscoveryConfig(ctx, cmd.MQTTTopicPrefix, monitors)
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
			responses := make([]*cmdResponse, len(monitors))
			wg.Add(len(monitors))
			for i, m := range monitors {
				go func(i int, m *inverterMonitor) {
					defer wg.Done()
					if i > 0 {
						select {
						case <-ctx.Done():
							return
						case <-time.After(time.Duration(i*100) * time.Millisecond):
						}
					}
					if ctx.Err() != nil {
						return
					}
					port, err := common.OpenPort(&common.PortOptions{
						Address:     m.Device,
						Mode:        mode,
						Type:        common.DeviceTypeFromString[cmd.DeviceType],
						ReadTimeout: cmd.ReadTimeout,
					})
					if err != nil {
						slog.Error("error opening device", "device", m.Device, "error", err)
						responses[i] = newCmdResponse(m, nil, []error{err})
						return
					}
					defer port.Close()
					ctxTo, cancel := context.WithTimeout(ctx, cmd.ReadTimeout)
					defer cancel()

					slog.Info("fetching info from inverter", "inverter-name", m.Device, "inverter-type", m.InverterType, "commands", m.Commands)
					// getMonitors already checked that the inverter type exists.
					results, errs := inverterDrivers[m.InverterType].run(ctxTo, port, cmd.Protocol, uint8(cmd.ModbusID), m.Commands)

					if ctx.Err() != nil {
						return
					}

					r := newCmdResponse(m, results, errs)
					responses[i] = r

					okCommands := []string{}
					for k, err := range r.Errors {
						if err == nil {
							okCommands = append(okCommands, m.Commands[k])
						}
					}
					slog.Info("publishing info from inverter", "inverter-name", m.Device, "commands", okCommands)
				}(i, m)
			}
			wg.Wait()
			if ctx.Err() != nil {
				return nil
			}
			for i, r := range responses {
				if r == nil {
					continue
				}
				r.ValidateResponses()
				r.Publish(ctx, cmd.MQTTTopicPrefix, i)
			}
			responses = nil
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(cmd.PollInterval):
			}
		}
	}
}

type cmdResponse struct {
	Responses []any
	Errors    []error
	monitor   *inverterMonitor
}

// newCmdResponse makes one result and one error per command of m. When a
// failure returns fewer entries (port not opened, no reader), every missing
// command gets an error, so Publish still clears its old data.
func newCmdResponse(m *inverterMonitor, results []any, errs []error) *cmdResponse {
	n := len(m.Commands)
	r := &cmdResponse{Responses: make([]any, n), Errors: make([]error, n), monitor: m}
	copy(r.Responses, results)
	copy(r.Errors, errs)
	for i := range n {
		if r.Responses[i] == nil && r.Errors[i] == nil {
			r.Errors[i] = errors.Join(errs...)
			if r.Errors[i] == nil {
				r.Errors[i] = fmt.Errorf("no response for %s", m.Commands[i])
			}
		}
	}
	return r
}

func (r *cmdResponse) ValidateResponses() {
	for i, resp := range r.Responses {
		v, ok := resp.(pi30.ResponseChecker)
		if !ok || v.Valid() {
			continue
		}
		r.Responses[i] = nil
		if r.Errors[i] == nil {
			r.Errors[i] = fmt.Errorf("invalid response for %v", r.monitor.Commands[i])
		}
	}
}

func (r *cmdResponse) Publish(ctx context.Context, topicPrefix string, cmdIndex int) {
	m := r.monitor
	for ic, ir := range r.Responses {
		if r.Errors[ic] != nil {
			slog.Error("error running command", "command", m.Commands[ic], "device", m.Device, "error", r.Errors[ic])
			ir = nil // Don't keep serving stale data.
		}
		if m.webServer != nil {
			m.webServer.Publish(fmt.Sprintf("%d/%s", cmdIndex+1, m.Commands[ic]), ir)
		}
	}

	if m.client != nil {
		m.publishToMQTT(ctx, topicPrefix, r.Responses, r.Errors)
	}

	if m.client == nil && m.webServer == nil {
		publishToStdout(m, r.Responses, r.Errors)
	}
}

func publishToStdout(im *inverterMonitor, results []any, errs []error) {
	for i, r := range results {
		if r == nil || (i < len(errs) && errs[i] != nil) {
			continue
		}
		fmt.Printf("%s -> %s\n=======================\n", im.Device, im.Commands[i])
		common.WriteTo(os.Stdout, r)
		fmt.Println()
	}
}

func invertersDiscoveryConfig(ctx context.Context, mqttTopicPrefix string, monitors []*inverterMonitor) {
	for _, m := range monitors {
		for _, c := range m.Commands {
			st := inverterDrivers[m.InverterType].discoveryStruct(c)
			if st == nil {
				continue
			}
			addStructDiscoveryConfig(ctx, m, st, mqttTopicPrefix)
		}
	}
}

func addStructDiscoveryConfig(ctx context.Context, m *inverterMonitor, st any, topicPrefix string) {
	tag := m.MQTTTag
	stateTopic := fmt.Sprintf("%s/sensor/%s_info/state", topicPrefix, tag)
	device := map[string]any{
		"identifiers": []string{tag},
		"name":        fmt.Sprintf("Inverter %s", tag),
		"model":       m.InverterType,
	}
	f := func(info map[string]string, _ any) {
		name := mqttha.Key(info["name"])
		config := mqttha.DiscoveryConfig(info, stateTopic, fmt.Sprintf("%s_%s", tag, name), device)
		topic := fmt.Sprintf("%s/sensor/%s_%s/config", topicPrefix, tag, name)
		if err := m.client.PublishDiscovery(ctx, topic, config); err != nil {
			slog.Error("mqtt error publishing", "error", err)
		}
	}
	common.TraverseStruct(st, f)
}

func (im *inverterMonitor) publishToMQTT(ctx context.Context, mqttTopicPrefix string, results []any, errs []error) {
	config := make(map[string]any)
	f := func(info map[string]string, value any) {
		config[info["name"]] = value
	}
	for i, st := range results {
		if errs[i] != nil {
			continue // Publish already logged it.
		}
		common.TraverseStruct(st, f)
	}
	if len(config) == 0 {
		return
	}
	config["device"] = map[string]string{
		"identifiers": im.MQTTTag,
	}
	topic := fmt.Sprintf("%s/sensor/%s_info/state", mqttTopicPrefix, im.MQTTTag)
	if err := im.client.PublishMap(ctx, topic, config, mqttha.NoRetain, mqttha.TopicAlias); err != nil {
		slog.Error("mqtt error publishing", "error", err)
	}
}

func getMonitors(args []string) ([]*inverterMonitor, error) {
	var monitors []*inverterMonitor
	for _, arg := range args {
		p := strings.SplitN(arg, ",", 4) // Increased split limit to 4 for inverter type
		if len(p) < 3 {
			return nil, fmt.Errorf("invalid inverter argument: '%s'. Expected <device>,<commands>,<mqtt_prefix>[,<inverter_type>]", arg)
		}
		dev := p[0]
		var cmds []string
		for c := range strings.SplitSeq(p[1], ":") {
			cmd := strings.TrimSpace(c)
			if cmd == "" {
				continue
			}
			cmds = append(cmds, cmd)
		}
		if len(cmds) == 0 {
			return nil, fmt.Errorf("no inverter commands in '%s'", arg)
		}
		prefix := p[2]
		inverterType := "pi30" // Default to pi30
		if len(p) > 3 {
			inverterType = p[3]
		}
		if _, ok := inverterDrivers[inverterType]; !ok {
			return nil, fmt.Errorf("invalid inverter type: '%s'. Must be one of %s", inverterType, InverterTypes())
		}
		monitors = append(monitors, &inverterMonitor{
			Device:       dev,
			Commands:     cmds,
			MQTTTag:      prefix,
			InverterType: inverterType,
		})
	}
	return monitors, nil
}
