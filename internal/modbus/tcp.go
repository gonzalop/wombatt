package modbus

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"sync/atomic"

	"wombatt/internal/common"
)

// TCPRTUHeader represents the 7-byte Modbus TCP MBAP header.
type TCPRTUHeader struct {
	TID    uint16
	PID    uint16
	Length uint16
	UnitID uint8
}

var tid atomic.Uint32

// TCP implements RegisterReader for the Modbus TCP protocol.
type TCP struct {
	port common.Port
}

// NewTCP creates a new Modbus TCP RegisterReader over port.
func NewTCP(port common.Port) RegisterReader {
	return &TCP{port: port}
}

// ReadHoldingRegisters requests 'count' holding registers from unit 'id' from the 'start' memory address.
// and reads the response back.
func (t *TCP) ReadHoldingRegisters(id uint8, start uint16, count uint8) ([]byte, error) {
	return t.readRegisters(id, ReadHoldingRegisters, start, count)
}

// ReadInputRegisters requests 'count' input registers from unit 'id' from the 'start' memory address.
// and reads the response back.
func (t *TCP) ReadInputRegisters(id uint8, start uint16, count uint8) ([]byte, error) {
	return t.readRegisters(id, ReadInputRegisters, start, count)
}

func (t *TCP) readRegisters(id uint8, functionCode RTUFunction, start uint16, count uint8) ([]byte, error) {
	// Drop any late reply to an earlier request that timed out.
	_ = t.port.ResetInputBuffer()
	raw := buildReadRequestRTUFrame(id, functionCode, start, uint16(count))
	tf := &TCPRTUHeader{
		TID:    uint16(tid.Add(1) & 0x0ffff),
		Length: uint16(len(raw)) - 2, // -2 for CRC
		UnitID: id,
	}

	var buf bytes.Buffer
	if err := binary.Write(&buf, binary.BigEndian, tf); err != nil {
		return nil, err
	}

	buf.Write(raw[1 : len(raw)-2]) // Exclude slave ID and CRC
	if _, err := t.port.Write(buf.Bytes()); err != nil {
		return nil, err
	}
	raw, err := t.ReadTCPResponse(tf.TID, id)
	if err != nil {
		return nil, err
	}
	return NewRTUFrame(raw).Data(), nil
}

// ReadTCPResponse reads and validates a Modbus TCP response matching tid and unitID.
func (t *TCP) ReadTCPResponse(tid uint16, unitID uint8) ([]byte, error) {
	mbap := make([]byte, 7)
	// The UnitID is not read at this moment
	if n, err := io.ReadFull(t.port, mbap[0:6]); err != nil {
		if err == io.ErrUnexpectedEOF {
			return nil, fmt.Errorf("short frame: read %d, want at least 6 bytes", n)
		}
		return nil, err
	}
	var header TCPRTUHeader
	if err := binary.Read(bytes.NewReader(mbap), binary.BigEndian, &header); err != nil {
		return nil, err
	}
	if header.TID != tid {
		return nil, fmt.Errorf("unexpected transaction ID: got 0x%04x; want 0x%04x", header.TID, tid)
	}
	if header.Length < 3 || int(header.Length) > MaxRTUFrameLength-2 { // Unit ID, function code, and 1..252 bytes of data.
		return nil, fmt.Errorf("invalid frame length: %d", header.Length)
	}
	rtu := make([]byte, int(header.Length)+2) // Add 2 more bytes because RTUFrame expects a CRC there.
	if n, err := io.ReadFull(t.port, rtu[0:len(rtu)-2]); err != nil {
		if err == io.ErrUnexpectedEOF {
			return nil, fmt.Errorf("short frame: read %d, want at least %d bytes", n, header.Length)
		}
		return nil, err
	}
	if rtu[0] != unitID {
		return nil, fmt.Errorf("unexpected unit ID: got 0x%02x; want 0x%02x", rtu[0], unitID)
	}
	if rtu[1]&0x80 != 0 {
		return nil, protocolError(rtu[2])
	}
	return rtu, nil
}
