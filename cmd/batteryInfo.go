package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"wombatt/internal/bms"
	"wombatt/internal/common"
	"wombatt/internal/modbus"

	"go.bug.st/serial"
)

// BatteryInfoCmd holds the flags for the battery-info command.
type BatteryInfoCmd struct {
	Address     string        `required:"" short:"p" help:"Serial port or address used for communication"`
	IDs         []uint        `required:"" short:"i" name:"battery-id" help:"IDs of the batteries to get info from."`
	ReadTimeout time.Duration `short:"t" default:"500ms" help:"Timeout when reading from serial ports"`
	BaudRate    uint          `short:"B" default:"9600" help:"Baud rate"`
	BMSType     string        `default:"EG4LLv2" help:"One of ${bms_types}" enum:"${bms_types}"`
	Protocol    string        `default:"auto" enum:"${protocols}" help:"One of ${protocols}"`
	DeviceType  string        `short:"T" default:"serial" enum:"${device_types}" help:"One of ${device_types}"`
}

// Run executes the battery-info command.
func (cmd *BatteryInfoCmd) Run(ctx context.Context) error {
	portOptions := &common.PortOptions{
		Address:     cmd.Address,
		Mode:        &serial.Mode{BaudRate: int(cmd.BaudRate)},
		Type:        common.DeviceTypeFromString[cmd.DeviceType],
		ReadTimeout: cmd.ReadTimeout,
	}
	battery, err := bms.Instance(string(cmd.BMSType))
	if err != nil {
		return fmt.Errorf("failed to create BMS instance: %w", err)
	}
	if cmd.Protocol == "auto" {
		cmd.Protocol = battery.DefaultProtocol(cmd.DeviceType)
	}
	port, err := common.OpenPort(portOptions)
	if err != nil {
		return fmt.Errorf("failed to open port: %w", err)
	}
	defer port.Close()
	reader, err := modbus.Reader(port, cmd.Protocol, string(cmd.BMSType))
	if err != nil {
		return err
	}
	var failed error
	for _, id := range cmd.IDs {
		if ctx.Err() != nil {
			return nil
		}
		binfo, err := battery.ReadInfo(ctx, reader, uint8(id), cmd.ReadTimeout)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			failed = errors.Join(failed, fmt.Errorf("error getting info of ID#%d: %w", id, err))
			if err := port.ReopenWithBackoff(ctx); err != nil {
				slog.Error("failed reopening port", "port", portOptions.Address, "error", err)
			}
			continue
		}
		if ctx.Err() != nil {
			return nil
		}
		extra, err := battery.ReadExtraInfo(ctx, reader, uint8(id), cmd.ReadTimeout)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			failed = errors.Join(failed, fmt.Errorf("error getting extra info of ID#%d: %w", id, err))
			if err := port.ReopenWithBackoff(ctx); err != nil {
				slog.Error("failed reopening port (extra)", "port", portOptions.Address, "error", err)
			}
			continue
		}
		if ctx.Err() != nil {
			return nil
		}
		fmt.Printf("Battery #%d\n===========\n", id)
		writeBatteryInfo(binfo)
		if extra != nil {
			writeBatteryInfo(extra)
		}
		fmt.Println()
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(50 * time.Millisecond):
		}
	}
	return failed
}

func writeBatteryInfo(bi any) {
	f := func(info map[string]string, value any) {
		name := info["name"]
		unit := info["unit"]
		name = strings.ReplaceAll(name, "_", " ")
		fmt.Printf("%s: %v%s\n", name, value, unit)
	}
	common.TraverseStruct(bi, f)
}
