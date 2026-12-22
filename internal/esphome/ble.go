// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package esphome

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

// cccdUUID is the Client Characteristic Configuration descriptor, written
// to turn notifications on.
const cccdUUID = 0x2902

// bluetoothBaseLow is the low half of the Bluetooth base UUID
// 0000xxxx-0000-1000-8000-00805F9B34FB; a 16- or 32-bit UUID is the high
// half's top 32 bits.
const bluetoothBaseLow = 0x800000805F9B34FB

// UUID is a 128-bit Bluetooth UUID as the API sends it: high and low half.
type UUID [2]uint64

// ShortUUID returns the UUID of a 16- or 32-bit Bluetooth UUID.
func ShortUUID(short uint32) UUID {
	return UUID{uint64(short)<<32 | 0x1000, bluetoothBaseLow}
}

// ParseUUID parses a UUID written as 4 or 8 hexadecimal digits, such as
// fff1, or as the full form with dashes.
func ParseUUID(s string) (UUID, error) {
	clean := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), "-", ""))
	clean = strings.TrimPrefix(clean, "0x")
	switch len(clean) {
	case 4, 8:
		v, err := strconv.ParseUint(clean, 16, 32)
		if err != nil {
			return UUID{}, fmt.Errorf("uuid %q is not hexadecimal", s)
		}
		return ShortUUID(uint32(v)), nil
	case 32:
		high, err1 := strconv.ParseUint(clean[:16], 16, 64)
		low, err2 := strconv.ParseUint(clean[16:], 16, 64)
		if err1 != nil || err2 != nil {
			return UUID{}, fmt.Errorf("uuid %q is not hexadecimal", s)
		}
		return UUID{high, low}, nil
	default:
		return UUID{}, fmt.Errorf("uuid %q must have 4, 8 or 32 hexadecimal digits", s)
	}
}

func (u UUID) String() string {
	if u[1] == bluetoothBaseLow && u[0]&0xFFFFFFFF == 0x1000 {
		return fmt.Sprintf("%04x", u[0]>>32)
	}
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", u[0]>>32, (u[0]>>16)&0xFFFF, u[0]&0xFFFF, u[1]>>48, u[1]&0xFFFFFFFFFFFF)
}

// decodeUUID reads a UUID as the API sends it: the two halves of a 128-bit
// UUID, or, to clients of API 1.12 and later, a 16- or 32-bit UUID in a
// separate field.
func decodeUUID(f fields, full, short protowire.Number) UUID {
	if parts := f.uints(full); len(parts) == 2 {
		return UUID{parts[0], parts[1]}
	}
	if v := f.uint(short); v != 0 {
		return ShortUUID(uint32(v))
	}
	return UUID{}
}

// Descriptor is a GATT descriptor.
type Descriptor struct {
	UUID   UUID
	Handle uint32
}

// Characteristic is a GATT characteristic.
type Characteristic struct {
	UUID        UUID
	Handle      uint32
	Properties  uint32
	Descriptors []Descriptor
}

// Service is a GATT service.
type Service struct {
	UUID            UUID
	Handle          uint32
	Characteristics []Characteristic
}

// FindCharacteristic finds a characteristic by UUID in the services.
func FindCharacteristic(services []Service, uuid UUID) (Characteristic, bool) {
	for _, s := range services {
		for _, ch := range s.Characteristics {
			if ch.UUID == uuid {
				return ch, true
			}
		}
	}
	return Characteristic{}, false
}

// Peripheral is a BLE device connected through the proxy.
type Peripheral struct {
	client  *Client
	address uint64
	MTU     uint32

	mu       sync.Mutex
	notify   map[uint32]func([]byte)
	done     chan struct{}
	err      error
	stopRecv func()
}

// Connect connects the proxy to a BLE device. The proxy needs the address
// type, which AddressType learns from the device's advertisements.
func (c *Client) Connect(ctx context.Context, address uint64, addressType uint32) (*Peripheral, error) {
	if c.info.ProxyFeatureFlags&featureActiveConnections == 0 {
		return nil, errors.New("esphome: the device is not a Bluetooth proxy with active connections")
	}
	if c.info.ProxyFeatureFlags&featureRemoteCaching == 0 {
		return nil, errors.New("esphome: the Bluetooth proxy firmware is too old; update ESPHome")
	}
	p := &Peripheral{
		client:  c,
		address: address,
		notify:  map[uint32]func([]byte){},
		done:    make(chan struct{}),
	}

	connected := make(chan error, 1)
	p.stopRecv = c.addHandler(func(t uint32, f fields) {
		if f.uint(1) != address {
			return
		}
		switch t {
		case msgBluetoothGATTNotifyDataResponse:
			p.mu.Lock()
			fn := p.notify[uint32(f.uint(2))]
			p.mu.Unlock()
			if fn != nil {
				fn(f.bytes(3))
			}
		case msgBluetoothDeviceConnectionResponse:
			var err error
			if !f.bool(2) {
				err = fmt.Errorf("esphome: %s disconnected (error %d)", FormatMAC(address), int32(f.uint(4)))
			} else {
				p.MTU = uint32(f.uint(3))
			}
			select {
			case connected <- err:
			default:
			}
			if err != nil {
				p.close(err)
			}
		}
	})

	request := builder(nil).
		uint(1, address).
		uint(2, requestConnectV3WithoutCache).
		bool(3, true).
		uint(4, uint64(addressType))
	if err := c.send(msgBluetoothDeviceRequest, request); err != nil {
		p.stopRecv()
		return nil, err
	}
	select {
	case err := <-connected:
		if err != nil {
			p.stopRecv()
			return nil, err
		}
	case <-c.done:
		p.stopRecv()
		return nil, c.Err()
	case <-ctx.Done():
		p.Disconnect()
		return nil, fmt.Errorf("esphome: connect %s: %w", FormatMAC(address), ctx.Err())
	}
	go func() {
		select {
		case <-c.done:
			p.close(c.Err())
		case <-p.done:
		}
	}()
	return p, nil
}

// Done is closed when the device disconnects.
func (p *Peripheral) Done() <-chan struct{} { return p.done }

// Err returns why the device disconnected.
func (p *Peripheral) Err() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

func (p *Peripheral) close(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return
	}
	if err == nil {
		err = ErrClosed
	}
	p.err = err
	close(p.done)
	if p.stopRecv != nil {
		go p.stopRecv()
	}
}

// disconnectWait bounds the wait for the proxy to confirm a disconnect.
const disconnectWait = 3 * time.Second

// Disconnect drops the BLE connection. It waits for the proxy to confirm,
// so the confirmation cannot be taken for the answer to a later connect.
func (p *Peripheral) Disconnect() {
	select {
	case <-p.done:
		return
	default:
	}
	if err := p.client.send(msgBluetoothDeviceRequest, builder(nil).uint(1, p.address).uint(2, requestDisconnect)); err == nil {
		select {
		case <-p.done:
		case <-p.client.done:
		case <-time.After(disconnectWait):
		}
	}
	p.close(ErrClosed)
}

// gattRequest sends a GATT request and waits for the response of type
// respType for this device, or a GATT error for handle.
func (p *Peripheral) gattRequest(ctx context.Context, msgType uint32, data []byte, respType uint32, handle uint32, what string) error {
	select {
	case <-p.done:
		return p.Err()
	default:
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-p.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	err := p.client.request(ctx, msgType, data, func(t uint32, f fields) (bool, error) {
		if f.uint(1) != p.address {
			return false, nil
		}
		switch t {
		case respType:
			return handle == 0 || uint32(f.uint(2)) == handle, nil
		case msgBluetoothGATTErrorResponse:
			if handle == 0 || uint32(f.uint(2)) == handle {
				return true, fmt.Errorf("esphome: %s failed with GATT error %d", what, int32(f.uint(3)))
			}
		}
		return false, nil
	})
	if err != nil && p.Err() != nil {
		return p.Err()
	}
	return err
}

// Services reads the GATT services of the device.
func (p *Peripheral) Services(ctx context.Context) ([]Service, error) {
	var mu sync.Mutex
	var services []Service
	err := p.client.request(ctx, msgBluetoothGATTGetServicesRequest, builder(nil).uint(1, p.address),
		func(t uint32, f fields) (bool, error) {
			if f.uint(1) != p.address {
				return false, nil
			}
			switch t {
			case msgBluetoothGATTGetServicesResponse:
				mu.Lock()
				defer mu.Unlock()
				for _, raw := range f.messages(2) {
					if s, err := decodeService(raw); err == nil {
						services = append(services, s)
					}
				}
			case msgBluetoothGATTGetServicesDone:
				return true, nil
			case msgBluetoothGATTErrorResponse:
				return true, fmt.Errorf("esphome: read services failed with GATT error %d", int32(f.uint(3)))
			case msgBluetoothDeviceConnectionResponse:
				if !f.bool(2) {
					return true, fmt.Errorf("esphome: %s disconnected", FormatMAC(p.address))
				}
			}
			return false, nil
		})
	mu.Lock()
	defer mu.Unlock()
	return services, err
}

func decodeService(raw []byte) (Service, error) {
	f, err := decodeFields(raw)
	if err != nil {
		return Service{}, err
	}
	s := Service{UUID: decodeUUID(f, 1, 4), Handle: uint32(f.uint(2))}
	for _, rawCh := range f.messages(3) {
		cf, err := decodeFields(rawCh)
		if err != nil {
			continue
		}
		ch := Characteristic{
			UUID:       decodeUUID(cf, 1, 5),
			Handle:     uint32(cf.uint(2)),
			Properties: uint32(cf.uint(3)),
		}
		for _, rawD := range cf.messages(4) {
			df, err := decodeFields(rawD)
			if err != nil {
				continue
			}
			ch.Descriptors = append(ch.Descriptors, Descriptor{UUID: decodeUUID(df, 1, 3), Handle: uint32(df.uint(2))})
		}
		s.Characteristics = append(s.Characteristics, ch)
	}
	return s, nil
}

// Subscribe turns notifications of a characteristic on and calls fn with
// each one. fn runs on the read loop and must not block.
func (p *Peripheral) Subscribe(ctx context.Context, ch Characteristic, fn func([]byte)) error {
	p.mu.Lock()
	p.notify[ch.Handle] = fn
	p.mu.Unlock()
	request := builder(nil).uint(1, p.address).uint(2, uint64(ch.Handle)).bool(3, true)
	if err := p.gattRequest(ctx, msgBluetoothGATTNotifyRequest, request, msgBluetoothGATTNotifyResponse, ch.Handle, "notify"); err != nil {
		return err
	}
	// With remote caching the proxy leaves the descriptor to the client.
	for _, d := range ch.Descriptors {
		if d.UUID == ShortUUID(cccdUUID) {
			data := builder(nil).uint(1, p.address).uint(2, uint64(d.Handle)).bytes(3, []byte{0x01, 0x00})
			return p.gattRequest(ctx, msgBluetoothGATTWriteDescriptorRequest, data, msgBluetoothGATTWriteResponse, d.Handle, "enable notifications")
		}
	}
	return nil
}

// Write writes data to a characteristic. With response it waits for the
// device to acknowledge it.
func (p *Peripheral) Write(ctx context.Context, handle uint32, data []byte, response bool) error {
	request := builder(nil).uint(1, p.address).uint(2, uint64(handle)).bool(3, response).bytes(4, data)
	if !response {
		select {
		case <-p.done:
			return p.Err()
		default:
		}
		return p.client.send(msgBluetoothGATTWriteRequest, request)
	}
	return p.gattRequest(ctx, msgBluetoothGATTWriteRequest, request, msgBluetoothGATTWriteResponse, handle, "write")
}
