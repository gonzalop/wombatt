// Package pi30 for interfacing with EG4 6500 inverters
package pi30

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"strconv"
	"strings"
	"time"

	"wombatt/internal/common"
)

// RunCommands executes each PI30 command in commands sequentially over port.
func RunCommands(ctx context.Context, port common.Port, commands []string) ([]any, []error) {
	var result []any
	var resultErr []error
	for i, cmd := range commands {
		if ctx.Err() != nil {
			result = append(result, nil)
			resultErr = append(resultErr, ctx.Err())
			continue
		}
		if i > 0 {
			select {
			case <-ctx.Done():
				result = append(result, nil)
				resultErr = append(resultErr, ctx.Err())
				continue
			case <-time.After(100 * time.Millisecond):
			}
		}
		r, err := RunCommand(ctx, port, cmd)
		result = append(result, r)
		resultErr = append(resultErr, err)
	}
	return result, resultErr
}

// RunCommand sends a single PI30 command with up to 3 attempts and decodes its response.
func RunCommand(ctx context.Context, port io.ReadWriter, cmd string) (any, error) {
	var lastErr error
	for attempt := range 3 {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(150 * time.Millisecond):
			}
		}
		// The port's read timeout bounds this exchange; a reply that arrives
		// after ctx is done is dropped.
		strs, err := exchange(port, cmd)
		if ctx.Err() != nil {
			return nil, fmt.Errorf("timed out sending %s: %w", cmd, ctx.Err())
		}
		if err != nil {
			return nil, errors.Join(lastErr, err)
		}

		switch len(strs) {
		case 0:
			return nil, fmt.Errorf("invalid response %s", cmd)
		case 1:
			if strs[0] == "NAK" {
				lastErr = fmt.Errorf("NAK received")
				continue
			}
		}
		result := StructForCommand(cmd)
		if err := decodeResponse(strs, result); err != nil {
			lastErr = fmt.Errorf("decode error for %s: %v", cmd, err)
			continue
		}
		return result, nil
	}
	return nil, lastErr
}

// exchange sends cmd and reads its response.
func exchange(port io.ReadWriter, cmd string) ([]string, error) {
	if err := sendCommand(port, cmd); err != nil {
		return nil, fmt.Errorf("send error in %s: %v", cmd, err)
	}
	resp, err := readResponse(port)
	if err != nil {
		return nil, fmt.Errorf("error reading response in %s: %v", cmd, err)
	}
	return resp, nil
}

// StructForCommand returns a pointer to the response struct corresponding to cmd.
func StructForCommand(cmd string) any {
	var result any
	switch cmd {
	case "Q1":
		result = &Q1Response{}
	case "QPIRI":
		result = &QPIRIResponse{}
	case "QPIGS":
		result = &QPIGSResponse{}
	case "QPIGS2":
		result = &QPIGS2Response{}
	default:
		if len(cmd) > 4 && cmd[0:4] == "QPGS" {
			result = &QPGSResponse{}
		} else {
			result = &EmptyResponse{}
		}
	}
	return result
}

func sendCommand(port io.Writer, command string) error {
	if flusher, ok := port.(interface{ ResetInputBuffer() error }); ok {
		_ = flusher.ResetInputBuffer()
	}
	var b bytes.Buffer
	b.WriteString(command)
	c := crc([]byte(command))
	b.WriteByte(byte((c >> 8)))
	b.WriteByte(byte(c & 0x0ff))
	b.WriteByte('\r')
	if _, err := port.Write(b.Bytes()); err != nil {
		return err
	}
	return nil
}

func readResponse(port io.Reader) ([]string, error) {
	r := bufio.NewReader(port)
	b, err := r.ReadSlice('\r')
	if err != nil {
		return nil, err
	}
	if b[0] != '(' {
		return nil, fmt.Errorf("wrong start for a response: got '%s' want '(')", string(b))
	}
	if len(b) < 4 {
		// Minimum response would be one for '(', one for CRC, one for '\r' and one for data
		return nil, fmt.Errorf("short response: '%v'", b)
	}

	computed := crc(b[0 : len(b)-3])
	received := uint16(b[len(b)-3])*256 + uint16(b[len(b)-2])
	if received != computed {
		slog.Error("crc error", "got", received, "want", computed)
		return nil, fmt.Errorf("crc error: got %04x, want %04x", received, computed)
	}
	s := string(b[1 : len(b)-3])
	result := strings.Split(s, " ")
	return result, nil
}

func decodeResponse(parts []string, target any) error {
	slog.Debug("decoding", "parts", parts)
	lenParts := len(parts)
	stValue := reflect.ValueOf(target).Elem()
	stType := stValue.Type()
	nfields := stType.NumField()
	if lenParts < nfields {
		slog.Warn("wrong number of fields", "got", lenParts, "want", nfields)
		nfields = lenParts
	}
	for i := range nfields {
		f := stType.Field(i)
		if f.Name == "_" {
			continue
		}
		v := stValue.Field(i)
		if err := setField(v, f, parts[i]); err != nil {
			return err
		}
	}
	return nil
}

func setField(v reflect.Value, f reflect.StructField, part string) error {
	base := 10
	if f.Tag.Get("parseas") == "binary" {
		base = 2
	}

	switch v.Kind() {
	case reflect.Int8:
		return setInt(v, part, base, 8, f.Name)
	case reflect.Uint8:
		return setUint(v, part, base, 8, f.Name)
	case reflect.Uint16:
		return setUint(v, part, base, 16, f.Name)
	case reflect.Int16:
		return setInt(v, part, 10, 16, f.Name)
	case reflect.Int:
		return setInt(v, part, 10, 32, f.Name)
	case reflect.Float32:
		val, err := strconv.ParseFloat(part, 32)
		if err != nil {
			return fmt.Errorf("error converting float type for %s: value '%s'", f.Name, part)
		}
		v.SetFloat(val)
		return nil
	case reflect.String:
		v.SetString(part)
		return nil
	default:
		return fmt.Errorf("unknown type: add %v", v.Type())
	}
}

func setInt(v reflect.Value, s string, base, bits int, name string) error {
	num, err := strconv.ParseInt(s, base, bits)
	if err != nil {
		return fmt.Errorf("error converting integer type for %s, value '%s: %v'", name, s, err)
	}
	v.SetInt(num)
	return nil
}

func setUint(v reflect.Value, s string, base, bits int, name string) error {
	num, err := strconv.ParseUint(s, base, bits)
	if err != nil {
		return fmt.Errorf("error converting integer type for %s, value '%s: %v'", name, s, err)
	}
	v.SetUint(num)
	return nil
}

// xmodemCRC returns the CRC-16/XMODEM (polynomial 0x1021, initial value 0)
// of data.
func xmodemCRC(data []byte) uint16 {
	var crc uint16
	for _, b := range data {
		crc ^= uint16(b) << 8
		for range 8 {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

func crc(data []byte) uint16 {
	crc := xmodemCRC(data)
	low := crc & 0xff
	if low == 0x28 || low == 0x0D || low == 0x0A {
		crc++
	}
	high := crc >> 8
	if high == 0x28 || high == 0x0D || high == 0x0A {
		crc += 256
	}
	return crc
}
