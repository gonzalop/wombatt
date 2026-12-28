package common

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"go.bug.st/serial"
)

// TestPort is an in-memory Port implementation used in tests.
type TestPort struct {
	reader io.Reader
	writer io.Writer
	dtype  DeviceType
}

// NewTestPort implements the Port interface
func NewTestPort(r io.Reader, w io.Writer, dtype DeviceType) *TestPort {
	return &TestPort{reader: r, writer: w, dtype: dtype}
}

func (tp *TestPort) Read(b []byte) (n int, err error) {
	return tp.reader.Read(b)
}

func (tp *TestPort) Write(b []byte) (n int, err error) {
	return tp.writer.Write(b)
}

// ReopenWithBackoff is a no-op for TestPort.
func (*TestPort) ReopenWithBackoff(context.Context) error {
	return nil
}

// ResetInputBuffer is a no-op for TestPort.
func (*TestPort) ResetInputBuffer() error {
	return nil
}

// SetReadTimeout is a no-op for TestPort.
func (*TestPort) SetReadTimeout(time.Duration) error {
	return nil
}

// Type returns the configured DeviceType for TestPort.
func (tp *TestPort) Type() DeviceType {
	return tp.dtype
}

// Close is a no-op for TestPort.
func (*TestPort) Close() error {
	return nil
}

// DeviceType represents the type of communication device.
type DeviceType int

const (
	// TestByteDevice is a device type used for testing purposes.
	TestByteDevice DeviceType = iota + 1
	// SerialDevice represents a serial port device.
	SerialDevice
	// HidRawDevice represents a HID raw device.
	HidRawDevice
	// TCPDevice represents a TCP network device.
	TCPDevice

	// DefaultMaxBackoffInterval caps the exponential backoff delay when reopening a port.
	DefaultMaxBackoffInterval = 20 * time.Second
)

// DeviceTypeFromString maps string representations of device types to their DeviceType constants.
var DeviceTypeFromString = map[string]DeviceType{
	"serial": SerialDevice,
	"hidraw": HidRawDevice,
	"tcp":    TCPDevice,
}

// PortOptions contains the necessary parameters for opening a communication port.
type PortOptions struct {
	*serial.Mode // Mode contains serial port settings like BaudRate, DataBits, etc.

	Type        DeviceType    // Type specifies the kind of device (e.g., SerialDevice, TCPDevice).
	Address     string        // Address is the port name (e.g., "/dev/ttyUSB0") or network address (e.g., "192.168.1.1:8080").
	ReadTimeout time.Duration // ReadTimeout specifies the timeout when reading from the device.
}

var deviceOpen = map[DeviceType]func(context.Context, *PortOptions) (Port, error){
	TestByteDevice: func(context.Context, *PortOptions) (Port, error) { panic("can't open a test device") },
	SerialDevice:   func(_ context.Context, opts *PortOptions) (Port, error) { return openSerial(opts) },
	HidRawDevice:   func(_ context.Context, opts *PortOptions) (Port, error) { return openHidRaw(opts) },
	TCPDevice:      openTCP,
}

// ErrReadTimeout is returned by Port.Read when no data arrived before the read timeout.
var ErrReadTimeout = errors.New("read timeout")

// IsTimeout reports whether err is a read timeout from any port type.
func IsTimeout(err error) bool {
	if errors.Is(err, ErrReadTimeout) || errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// readDeadliner is implemented by net.Conn and by pollable *os.File (e.g. hidraw).
type readDeadliner interface {
	SetReadDeadline(time.Time) error
}

type internalPort struct {
	ReadWriteCloser io.ReadWriteCloser
	*PortOptions

	mu        sync.Mutex // For protecting ReadWriteCloser pointer and reopenGen access
	reopenGen uint64
	reopenMu  sync.Mutex // For serializing ReopenWithBackoff
}

func (p *internalPort) Read(b []byte) (n int, err error) {
	p.mu.Lock()
	rwc := p.ReadWriteCloser
	var timeout time.Duration
	if p.PortOptions != nil {
		timeout = p.PortOptions.ReadTimeout
	}
	p.mu.Unlock()
	if rwc == nil {
		return 0, fmt.Errorf("port is closed")
	}
	if d, ok := rwc.(readDeadliner); ok && timeout > 0 {
		_ = d.SetReadDeadline(time.Now().Add(timeout))
	}
	n, err = rwc.Read(b)
	if n == 0 && err == nil && len(b) > 0 {
		return 0, ErrReadTimeout
	}
	return n, err
}

func (p *internalPort) Write(b []byte) (n int, err error) {
	p.mu.Lock()
	rwc := p.ReadWriteCloser
	p.mu.Unlock()
	if rwc == nil {
		return 0, fmt.Errorf("port is closed")
	}
	return rwc.Write(b)
}

func (p *internalPort) Close() error {
	return p.close()
}

func (p *internalPort) close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ReadWriteCloser == nil {
		return nil
	}
	err := p.ReadWriteCloser.Close()
	p.ReadWriteCloser = nil
	return err
}

// openSerial opens a serial port based on the provided options.
func openSerial(opts *PortOptions) (Port, error) {
	p, err := serial.Open(opts.Address, opts.Mode)
	if err != nil {
		return nil, err
	}
	readTimeout := 5 * time.Second
	if opts.ReadTimeout > 0 {
		readTimeout = opts.ReadTimeout
	}
	_ = p.SetReadTimeout(readTimeout)
	_ = p.ResetInputBuffer()
	_ = p.ResetOutputBuffer()
	o := *opts
	return &internalPort{ReadWriteCloser: p, PortOptions: &o}, nil
}

// openHidRaw opens a HID raw device (e.g., a file representing the device) based on the provided options.
func openHidRaw(opts *PortOptions) (Port, error) {
	// TODO: maybe try to emulate the baud rate from opts?
	slog.Debug("opening file", "file", opts.Address)
	f, err := os.OpenFile(opts.Address, os.O_RDWR, 0755)
	if err != nil {
		return nil, err
	}
	o := *opts
	if o.ReadTimeout == 0 {
		// Without a deadline a silent device blocks Read forever.
		o.ReadTimeout = 5 * time.Second
	}
	return &internalPort{ReadWriteCloser: f, PortOptions: &o}, nil
}

// openTCP opens a TCP connection based on the provided options.
func openTCP(ctx context.Context, opts *PortOptions) (Port, error) {
	slog.Debug("dialing TCP server", "address", opts.Address)
	timeout := 3 * time.Second
	if opts.ReadTimeout > 0 {
		timeout = opts.ReadTimeout
	}
	conn, err := (&net.Dialer{Timeout: timeout}).DialContext(ctx, "tcp", opts.Address)
	if err != nil {
		return nil, err
	}
	o := *opts
	if o.ReadTimeout == 0 {
		o.ReadTimeout = timeout
	}
	_ = conn.SetReadDeadline(time.Now().Add(o.ReadTimeout))
	return &internalPort{ReadWriteCloser: conn, PortOptions: &o}, nil
}

// Port defines the interface for a communication port (e.g., serial, TCP, HID).
type Port interface {
	io.ReadWriteCloser
	// ReopenWithBackoff attempts to close and then reopen the port with exponential backoff.
	// It returns an error if the port cannot be reopened after multiple retries
	// or ctx is canceled.
	ReopenWithBackoff(ctx context.Context) error
	// ResetInputBuffer flushes/clears any unread data in the input buffer.
	ResetInputBuffer() error
	// SetReadTimeout sets the timeout for reading operations on the underlying device connection.
	SetReadTimeout(d time.Duration) error
	// Type returns the DeviceType of the port.
	Type() DeviceType
}

// OpenPort opens a device.
func OpenPort(opts *PortOptions) (Port, error) {
	return openPort(context.Background(), opts)
}

func openPort(ctx context.Context, opts *PortOptions) (Port, error) {
	open := deviceOpen[opts.Type]
	if open == nil {
		return nil, fmt.Errorf("invalid device type: %v", opts.Type)
	}
	c, err := open(ctx, opts)
	if err != nil {
		return nil, fmt.Errorf("error opening '%s': %w", opts.Address, err)
	}
	return c, nil
}

// OpenPortWithBackoff will keep trying to successfully open a new port for up to the specified duration,
// or until ctx is canceled.
func OpenPortWithBackoff(ctx context.Context, opts *PortOptions, d time.Duration) (Port, error) {
	if d == 0 {
		d = DefaultMaxBackoffInterval * 2
	}
	start := time.Now()
	delay := 500 * time.Millisecond
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		port, err := openPort(ctx, opts)
		if err == nil {
			if cerr := ctx.Err(); cerr != nil {
				_ = port.Close()
				return nil, cerr
			}
			return port, nil
		}
		elapsed := time.Since(start)
		if elapsed >= d {
			return nil, err
		}
		slog.Debug("backing off after error", "address", opts.Address, "error", err, "elapsed", elapsed)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(min(delay, d-elapsed)):
		}
		delay = min(delay*2, DefaultMaxBackoffInterval)
	}
}

func (p *internalPort) Type() DeviceType {
	return p.PortOptions.Type
}

// ReopenWithBackoff attempts to close the current port and then re-open it
// with an exponential backoff strategy until it succeeds.
func (p *internalPort) ReopenWithBackoff(ctx context.Context) error {
	p.mu.Lock()
	gen := p.reopenGen
	p.mu.Unlock()

	p.reopenMu.Lock()
	defer p.reopenMu.Unlock()

	p.mu.Lock()
	alreadyReopened := p.ReadWriteCloser != nil && p.reopenGen != gen
	p.mu.Unlock()
	if alreadyReopened {
		return nil
	}

	p.close()
	port, err := OpenPortWithBackoff(ctx, p.PortOptions, 0)
	if port != nil {
		p.mu.Lock()
		// OpenPortWithBackoff might return a Port interface.
		// Since OpenPort returns an *internalPort, we need to extract the ReadWriteCloser from it.
		if ip, ok := port.(*internalPort); ok {
			p.ReadWriteCloser = ip.ReadWriteCloser
		} else {
			p.ReadWriteCloser = port
		}
		p.reopenGen++
		p.mu.Unlock()
	}
	return err
}

func (p *internalPort) ResetInputBuffer() error {
	p.mu.Lock()
	rwc := p.ReadWriteCloser
	p.mu.Unlock()
	if rwc == nil {
		return fmt.Errorf("port is closed")
	}
	if flusher, ok := rwc.(interface{ ResetInputBuffer() error }); ok {
		return flusher.ResetInputBuffer()
	}
	if conn, ok := rwc.(net.Conn); ok {
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Millisecond))
		buf := make([]byte, 256)
		for {
			n, err := conn.Read(buf)
			if n == 0 || err != nil {
				break
			}
		}
		if p.PortOptions != nil && p.PortOptions.ReadTimeout > 0 {
			_ = conn.SetReadDeadline(time.Now().Add(p.PortOptions.ReadTimeout))
		} else {
			_ = conn.SetReadDeadline(time.Time{})
		}
	}
	return nil
}

func (p *internalPort) SetReadTimeout(d time.Duration) error {
	p.mu.Lock()
	rwc := p.ReadWriteCloser
	if p.PortOptions != nil {
		p.PortOptions.ReadTimeout = d
	}
	p.mu.Unlock()
	if rwc == nil {
		return fmt.Errorf("port is closed")
	}
	if sp, ok := rwc.(serial.Port); ok {
		return sp.SetReadTimeout(d)
	}
	if dl, ok := rwc.(readDeadliner); ok {
		deadline := time.Time{}
		if d > 0 {
			deadline = time.Now().Add(d)
		}
		if err := dl.SetReadDeadline(deadline); err != nil && !errors.Is(err, os.ErrNoDeadline) {
			return err
		}
	}
	return nil
}

// NewSerialMode creates a serial.Mode after validating the parity string ("N", "E", or "O").
func NewSerialMode(baudRate, dataBits, stopBits int, parity string) (*serial.Mode, error) {
	var serialParity serial.Parity
	switch strings.ToUpper(parity) {
	case "N":
		serialParity = serial.NoParity
	case "E":
		serialParity = serial.EvenParity
	case "O":
		serialParity = serial.OddParity
	default:
		return nil, fmt.Errorf("invalid parity: %s", parity)
	}

	return &serial.Mode{
		BaudRate: baudRate,
		DataBits: dataBits,
		StopBits: serial.StopBits(stopBits),
		Parity:   serialParity,
	}, nil
}
