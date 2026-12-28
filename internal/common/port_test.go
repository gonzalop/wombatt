package common

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestInternalPortNilCheck(t *testing.T) {
	p := &internalPort{
		ReadWriteCloser: nil,
	}

	buf := make([]byte, 10)
	n, err := p.Read(buf)
	assert.Equal(t, 0, n)
	assert.Error(t, err)
	assert.Equal(t, "port is closed", err.Error())

	n, err = p.Write(buf)
	assert.Equal(t, 0, n)
	assert.Error(t, err)
	assert.Equal(t, "port is closed", err.Error())

	err = p.Close()
	assert.NoError(t, err)
}

type closeTrackingRWC struct {
	io.ReadWriter
	closed bool
}

func (c *closeTrackingRWC) Close() error {
	c.closed = true
	return nil
}

func TestReopenWithBackoff_CancelMidOpenClosesNewPort(t *testing.T) {
	const testCancelType DeviceType = 250
	ctx, cancel := context.WithCancel(t.Context())

	opened := &closeTrackingRWC{}
	deviceOpen[testCancelType] = func(_ context.Context, opts *PortOptions) (Port, error) {
		cancel() // simulate shutdown arriving while open is completing
		return &internalPort{ReadWriteCloser: opened, PortOptions: opts}, nil
	}
	t.Cleanup(func() { delete(deviceOpen, testCancelType) })

	old := &closeTrackingRWC{}
	p := &internalPort{
		ReadWriteCloser: old,
		PortOptions:     &PortOptions{Type: testCancelType, Address: "fake"},
	}

	err := p.ReopenWithBackoff(ctx)
	assert.ErrorIs(t, err, context.Canceled)
	assert.True(t, old.closed, "previous handle should be closed")
	assert.True(t, opened.closed, "newly opened handle should be closed on mid-open cancel")
	assert.Nil(t, p.ReadWriteCloser, "cancelled reopen must not install handle")
}

func TestReopenWithBackoff_ConcurrentDoesNotCloseFreshPort(t *testing.T) {
	const testConcurrentType DeviceType = 251

	opening := make(chan struct{})
	release := make(chan struct{})
	var opens atomic.Int32
	fresh := &closeTrackingRWC{}

	deviceOpen[testConcurrentType] = func(_ context.Context, opts *PortOptions) (Port, error) {
		if opens.Add(1) == 1 {
			close(opening)
			<-release
			return &internalPort{ReadWriteCloser: fresh, PortOptions: opts}, nil
		}
		return &internalPort{ReadWriteCloser: &closeTrackingRWC{}, PortOptions: opts}, nil
	}
	t.Cleanup(func() { delete(deviceOpen, testConcurrentType) })

	old := &closeTrackingRWC{}
	p := &internalPort{
		ReadWriteCloser: old,
		PortOptions:     &PortOptions{Type: testConcurrentType, Address: "fake"},
	}

	err1 := make(chan error, 1)
	go func() { err1 <- p.ReopenWithBackoff(t.Context()) }()
	<-opening

	// Launch second caller while first is mid-open; both saw the same generation.
	err2 := make(chan error, 1)
	go func() { err2 <- p.ReopenWithBackoff(t.Context()) }()
	time.Sleep(10 * time.Millisecond)
	close(release)

	assert.NoError(t, <-err1)
	assert.NoError(t, <-err2)
	assert.Equal(t, int32(1), opens.Load(), "second caller must not reopen again")
	assert.True(t, old.closed, "old handle should be closed")
	assert.False(t, fresh.closed, "fresh handle must not be closed by waiting caller")
	assert.Equal(t, fresh, p.ReadWriteCloser)
}
