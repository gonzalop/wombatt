package common_test

import (
	"bytes"
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"wombatt/internal/common"

	"github.com/stretchr/testify/assert"
)

func TestNewTestPort(t *testing.T) {
	reader := bytes.NewBufferString("test read")
	writer := &bytes.Buffer{}
	dType := common.TestByteDevice

	port := common.NewTestPort(reader, writer, dType)

	assert.NotNil(t, port)
	assert.Equal(t, dType, port.Type())

	// Test Read
	buf := make([]byte, 9)
	n, err := port.Read(buf)
	assert.NoError(t, err)
	assert.Equal(t, 9, n)
	assert.Equal(t, "test read", string(buf))

	// Test Write
	n, err = port.Write([]byte("test write"))
	assert.NoError(t, err)
	assert.Equal(t, 10, n)
	assert.Equal(t, "test write", writer.String())
}

func TestNewSerialMode_InvalidParity(t *testing.T) {
	_, err := common.NewSerialMode(9600, 8, 1, "X")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid parity: X")
}

func TestOpenPort_InvalidDeviceType(t *testing.T) {
	_, err := common.OpenPort(&common.PortOptions{
		Type:    common.DeviceType(99),
		Address: "/dev/ttyUSB0",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid device type: 99")
}

func TestOpenPort_TestByteDevicePanics(t *testing.T) {
	opts := &common.PortOptions{
		Type: common.TestByteDevice,
	}
	assert.Panics(t, func() {
		_, err := common.OpenPort(opts)
		assert.Error(t, err)
	}, "OpenPort with TestByteDevice should panic")
}

func TestOpenPort_SerialDeviceFails(t *testing.T) {
	opts := &common.PortOptions{
		Type:    common.SerialDevice,
		Address: "/dev/nonexistent",
	}
	_, err := common.OpenPort(opts)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "error opening '/dev/nonexistent':")
}

func TestOpenPort_HidRawDeviceFails(t *testing.T) {
	opts := &common.PortOptions{
		Type:    common.HidRawDevice,
		Address: "/dev/nonexistent_hidraw",
	}
	_, err := common.OpenPort(opts)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "error opening '/dev/nonexistent_hidraw':")
}

func TestOpenPort_TCPDeviceFails(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	opts := &common.PortOptions{
		Type:    common.TCPDevice,
		Address: addr,
	}
	_, err = common.OpenPort(opts)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "error opening '"+addr+"':")
}

func TestOpenPortWithBackoffStopsOnCancel(t *testing.T) {
	// Grab a free port and close it so dialing it fails right away.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	port, err := common.OpenPortWithBackoff(ctx, &common.PortOptions{Type: common.TCPDevice, Address: addr}, 0)
	assert.Nil(t, port)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 2*time.Second)
}

func TestTCPReadDeadline(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		conn, err := ln.Accept()
		if err == nil {
			defer conn.Close()
			<-done
		}
	})
	defer func() {
		close(done)
		ln.Close()
		wg.Wait()
	}()

	opts := &common.PortOptions{
		Type:        common.TCPDevice,
		Address:     ln.Addr().String(),
		ReadTimeout: 100 * time.Millisecond,
	}
	port, err := common.OpenPort(opts)
	assert.NoError(t, err)
	defer port.Close()

	buf := make([]byte, 10)
	start := time.Now()
	_, err = port.Read(buf)
	duration := time.Since(start)

	assert.True(t, common.IsTimeout(err), "want timeout error, got %v", err)
	// Generous bound: only catches a missing deadline, not scheduler jitter.
	assert.Less(t, duration, 2*time.Second)
}

func TestReopenWithBackoff_Concurrent(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()

	opts := &common.PortOptions{
		Type:        common.TCPDevice,
		Address:     ln.Addr().String(),
		ReadTimeout: 100 * time.Millisecond,
	}
	port, err := common.OpenPort(opts)
	assert.NoError(t, err)
	defer port.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	done := make(chan error, 2)
	go func() {
		done <- port.ReopenWithBackoff(ctx)
	}()
	go func() {
		done <- port.ReopenWithBackoff(ctx)
	}()

	err1 := <-done
	err2 := <-done
	assert.NoError(t, err1)
	assert.NoError(t, err2)
}

func TestTCPResetInputBuffer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	sendGood := make(chan struct{})
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("stale-bytes"))
		<-sendGood
		_, _ = conn.Write([]byte("good"))
		<-sendGood // wait for the test to finish reading
	}()

	port, err := common.OpenPort(&common.PortOptions{
		Type:        common.TCPDevice,
		Address:     ln.Addr().String(),
		ReadTimeout: 2 * time.Second,
	})
	assert.NoError(t, err)
	defer port.Close()

	// Read one byte so the stale write is known to be in the receive buffer.
	one := make([]byte, 1)
	_, err = port.Read(one)
	assert.NoError(t, err)

	assert.NoError(t, port.ResetInputBuffer())
	sendGood <- struct{}{}

	buf := make([]byte, 32)
	n, err := port.Read(buf)
	assert.NoError(t, err)
	assert.Equal(t, "good", string(buf[:n]))
	close(sendGood)
}

func TestTCPSetReadTimeoutZeroClearsDeadline(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		// Reply well after the original 50ms timeout would have fired.
		time.Sleep(300 * time.Millisecond)
		_, _ = conn.Write([]byte("late"))
	}()

	port, err := common.OpenPort(&common.PortOptions{
		Type:        common.TCPDevice,
		Address:     ln.Addr().String(),
		ReadTimeout: 50 * time.Millisecond,
	})
	assert.NoError(t, err)
	defer port.Close()

	assert.NoError(t, port.SetReadTimeout(0))
	buf := make([]byte, 8)
	n, err := port.Read(buf)
	assert.NoError(t, err)
	assert.Equal(t, "late", string(buf[:n]))
}

func TestReopenWithBackoff_CancelledContextDoesNotLeak(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	accepted := make(chan net.Conn, 2)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepted <- c
		}
	}()

	port, err := common.OpenPort(&common.PortOptions{
		Type:        common.TCPDevice,
		Address:     ln.Addr().String(),
		ReadTimeout: 50 * time.Millisecond,
	})
	assert.NoError(t, err)
	defer port.Close()

	first := <-accepted
	defer first.Close()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err = port.ReopenWithBackoff(ctx)
	assert.ErrorIs(t, err, context.Canceled)

	select {
	case second := <-accepted:
		_ = second.Close()
		t.Fatal("ReopenWithBackoff opened a new connection despite cancelled context")
	default:
	}
}
