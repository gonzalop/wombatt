package common

import (
	"context"
	"io"
	"testing"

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
