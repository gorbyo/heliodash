// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

// Package esphome is a client of the ESPHome native API, limited to what a
// Bluetooth proxy needs: it connects through the proxy to a BLE device,
// writes to its characteristics and receives its notifications.
//
// A Bluetooth proxy serves its Bluetooth connections to one API client at a
// time, the one that subscribed to advertisements last. The client takes
// that subscription, so a proxy used here must not be used by Home
// Assistant for Bluetooth at the same time.
package esphome

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultPort is the TCP port of the ESPHome native API.
const DefaultPort = 6053

// ErrClosed reports that the API connection is closed.
var ErrClosed = errors.New("esphome: connection closed")

// Options configure a connection to a device.
type Options struct {
	// Address is host:port of the device; the port defaults to DefaultPort.
	Address string
	// Key is the API encryption key in base64; empty connects unencrypted.
	Key string
	// ClientInfo names the client to the device.
	ClientInfo string
	// Timeout bounds the connection setup.
	Timeout time.Duration
}

// DeviceInfo is what the device reports about itself.
type DeviceInfo struct {
	Name              string
	MACAddress        string
	ESPHomeVersion    string
	Model             string
	ProxyFeatureFlags uint32
}

// Client is one API connection to an ESPHome device. Its methods are safe
// for concurrent use.
type Client struct {
	conn  net.Conn
	frame framer
	info  DeviceInfo

	mu        sync.Mutex
	handlers  map[int]handler
	nextID    int
	addrTypes map[uint64]uint32
	err       error
	done      chan struct{}
}

// handler receives every incoming message until it is removed.
type handler func(msgType uint32, f fields)

// Dial connects to a device, logs in, reads its device info and subscribes
// to Bluetooth advertisements, which also makes the client the receiver of
// the proxy's Bluetooth connection events.
func Dial(ctx context.Context, opts Options) (*Client, error) {
	address := opts.Address
	if _, _, err := net.SplitHostPort(address); err != nil {
		address = net.JoinHostPort(address, strconv.Itoa(DefaultPort))
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)

	c := &Client{
		conn:      conn,
		handlers:  map[int]handler{},
		addrTypes: map[uint64]uint32{},
		done:      make(chan struct{}),
	}
	if err := c.setup(opts); err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	go c.readLoop()
	if err := c.send(msgSubscribeBLEAdvertisementsRequest, builder(nil).uint(1, subscribeRawAdvertisements)); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// setup runs the handshake, hello, login and device info exchange before
// the read loop starts.
func (c *Client) setup(opts Options) error {
	if opts.Key != "" {
		psk, err := DecodeKey(opts.Key)
		if err != nil {
			return err
		}
		f, err := newNoiseFramer(c.conn, psk)
		if err != nil {
			return err
		}
		c.frame = f
	} else {
		c.frame = newPlainFramer(c.conn)
	}

	clientInfo := opts.ClientInfo
	if clientInfo == "" {
		clientInfo = "HelioDash"
	}
	hello := builder(nil).string(1, clientInfo).uint(2, apiVersionMajor).uint(3, apiVersionMinor)
	if err := c.frame.writeMessage(msgHelloRequest, hello); err != nil {
		return err
	}
	if _, err := c.expect(msgHelloResponse); err != nil {
		return fmt.Errorf("esphome: hello: %w", err)
	}
	// Devices without a password ignore the login; newer firmware has no
	// passwords and sends no answer, so none is awaited.
	if err := c.frame.writeMessage(msgAuthenticationRequest, nil); err != nil {
		return err
	}
	if err := c.frame.writeMessage(msgDeviceInfoRequest, nil); err != nil {
		return err
	}
	info, err := c.expect(msgDeviceInfoResponse)
	if err != nil {
		return fmt.Errorf("esphome: device info: %w", err)
	}
	c.info = DeviceInfo{
		Name:              info.string(2),
		MACAddress:        info.string(3),
		ESPHomeVersion:    info.string(4),
		Model:             info.string(6),
		ProxyFeatureFlags: uint32(info.uint(15)),
	}
	return nil
}

// expect reads messages until one of msgType arrives, answering pings and
// skipping the rest. It is used before the read loop runs.
func (c *Client) expect(msgType uint32) (fields, error) {
	for {
		t, data, err := c.frame.readMessage()
		if err != nil {
			return nil, err
		}
		switch t {
		case msgType:
			return decodeFields(data)
		case msgPingRequest:
			if err := c.frame.writeMessage(msgPingResponse, nil); err != nil {
				return nil, err
			}
		case msgDisconnectRequest:
			_ = c.frame.writeMessage(msgDisconnectResponse, nil)
			return nil, errors.New("esphome: the device closed the connection")
		}
	}
}

// Info returns what the device reported about itself.
func (c *Client) Info() DeviceInfo { return c.info }

// Done is closed when the connection ends.
func (c *Client) Done() <-chan struct{} { return c.done }

// Err returns why the connection ended, nil while it is open.
func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Close ends the connection.
func (c *Client) Close() error {
	select {
	case <-c.done:
		return nil
	default:
	}
	_ = c.frame.writeMessage(msgDisconnectRequest, nil)
	c.fail(ErrClosed)
	return nil
}

func (c *Client) fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return
	}
	c.err = err
	_ = c.conn.Close()
	close(c.done)
}

func (c *Client) readLoop() {
	for {
		t, data, err := c.frame.readMessage()
		if err != nil {
			c.fail(fmt.Errorf("esphome: read: %w", err))
			return
		}
		switch t {
		case msgPingRequest:
			_ = c.send(msgPingResponse, nil)
			continue
		case msgDisconnectRequest:
			_ = c.send(msgDisconnectResponse, nil)
			c.fail(errors.New("esphome: the device closed the connection"))
			return
		case msgBluetoothLERawAdvertisements:
			c.recordAdvertisements(data)
			continue
		}
		f, err := decodeFields(data)
		if err != nil {
			continue
		}
		c.mu.Lock()
		handlers := make([]handler, 0, len(c.handlers))
		for _, h := range c.handlers {
			handlers = append(handlers, h)
		}
		c.mu.Unlock()
		for _, h := range handlers {
			h(t, f)
		}
	}
}

// recordAdvertisements remembers the address type of each advertiser, which
// a connection request needs.
func (c *Client) recordAdvertisements(data []byte) {
	f, err := decodeFields(data)
	if err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, raw := range f.messages(1) {
		adv, err := decodeFields(raw)
		if err != nil {
			continue
		}
		c.addrTypes[adv.uint(1)] = uint32(adv.uint(3))
	}
}

func (c *Client) send(msgType uint32, data []byte) error {
	select {
	case <-c.done:
		return c.Err()
	default:
	}
	if err := c.frame.writeMessage(msgType, data); err != nil {
		c.fail(fmt.Errorf("esphome: write: %w", err))
		return err
	}
	return nil
}

func (c *Client) addHandler(h handler) func() {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := c.nextID
	c.nextID++
	c.handlers[id] = h
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.handlers, id)
	}
}

// request sends a message and waits until match reports the answer: done
// with err nil for success or an error.
func (c *Client) request(ctx context.Context, msgType uint32, data []byte, match func(t uint32, f fields) (bool, error)) error {
	result := make(chan error, 1)
	remove := c.addHandler(func(t uint32, f fields) {
		if done, err := match(t, f); done {
			select {
			case result <- err:
			default:
			}
		}
	})
	defer remove()
	if err := c.send(msgType, data); err != nil {
		return err
	}
	select {
	case err := <-result:
		return err
	case <-c.done:
		return c.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}

// AddressType returns the BLE address type of a device as its
// advertisements report it, waiting for one until ctx ends.
func (c *Client) AddressType(ctx context.Context, address uint64) (uint32, error) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		c.mu.Lock()
		t, ok := c.addrTypes[address]
		c.mu.Unlock()
		if ok {
			return t, nil
		}
		select {
		case <-ticker.C:
		case <-c.done:
			return 0, c.Err()
		case <-ctx.Done():
			return 0, fmt.Errorf("esphome: no advertisement from %s: %w", FormatMAC(address), ctx.Err())
		}
	}
}

// ParseMAC parses a Bluetooth address such as AA:BB:CC:DD:EE:FF into the
// number the API uses.
func ParseMAC(mac string) (uint64, error) {
	clean := strings.NewReplacer(":", "", "-", "", ".", "").Replace(strings.TrimSpace(mac))
	if len(clean) != 12 {
		return 0, fmt.Errorf("bluetooth address %q must have 6 bytes, as AA:BB:CC:DD:EE:FF", mac)
	}
	v, err := strconv.ParseUint(clean, 16, 64)
	if err != nil {
		return 0, fmt.Errorf("bluetooth address %q is not hexadecimal", mac)
	}
	return v, nil
}

// FormatMAC formats a Bluetooth address as AA:BB:CC:DD:EE:FF.
func FormatMAC(address uint64) string {
	var b strings.Builder
	for i := 5; i >= 0; i-- {
		fmt.Fprintf(&b, "%02X", byte(address>>(8*i)))
		if i > 0 {
			b.WriteByte(':')
		}
	}
	return b.String()
}
