// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/esphome"
)

const (
	// bleConnectTimeout bounds connecting the proxy to the device and
	// reading its services, which takes longer than one request.
	bleConnectTimeout = 30 * time.Second
	// bleAdvertisementWait is how long a connection waits for an
	// advertisement that tells the device's address type.
	bleAdvertisementWait = 10 * time.Second

	propertyWriteWithoutResponse = 0x04
	propertyWrite                = 0x08
)

// bleClientHandler sends Modbus RTU frames to a BLE device, such as a Seplos
// BMS V3, through an ESPHome Bluetooth proxy: requests are written to one
// characteristic and responses arrive as notifications of another.
type bleClientHandler struct {
	rtuPackager
	opts       esphome.Options
	address    uint64
	notifyUUID esphome.UUID
	writeUUID  esphome.UUID
	timeout    time.Duration

	mu         sync.Mutex
	release    func()
	peripheral *esphome.Peripheral
	write      esphome.Characteristic
	withResp   bool
	frames     *frameQueue
}

func newBLEClientHandler(serial config.SerialConfig, slaveID byte) (*bleClientHandler, error) {
	proxy, ok := config.ESPHomeAddress(serial.Port)
	if !ok {
		return nil, errors.New("esphome_ble needs a port such as esphome://proxy.local:6053")
	}
	address, err := esphome.ParseMAC(serial.BLEAddress)
	if err != nil {
		return nil, err
	}
	notifyUUID, err := esphome.ParseUUID(serial.BLENotifyUUIDOrDefault())
	if err != nil {
		return nil, err
	}
	writeUUID, err := esphome.ParseUUID(serial.BLEWriteUUIDOrDefault())
	if err != nil {
		return nil, err
	}
	hostname, _ := os.Hostname()
	h := &bleClientHandler{
		opts: esphome.Options{
			Address:    proxy,
			Key:        serial.APIKey,
			ClientInfo: "HelioDash " + hostname,
			Timeout:    serial.Timeout.Duration,
		},
		address:    address,
		notifyUUID: notifyUUID,
		writeUUID:  writeUUID,
		timeout:    serial.Timeout.Duration,
	}
	h.slaveID = slaveID
	return h, nil
}

func (h *bleClientHandler) Connect() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.connectLocked()
}

// setTimeout changes how long the following requests wait for an answer.
func (h *bleClientHandler) setTimeout(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.timeout = d
}

func (h *bleClientHandler) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closeLocked()
	return nil
}

func (h *bleClientHandler) connectLocked() error {
	if h.peripheral != nil {
		select {
		case <-h.peripheral.Done():
			h.closeLocked()
		default:
			return nil
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), bleConnectTimeout)
	defer cancel()
	client, release, err := esphome.Acquire(ctx, h.opts)
	if err != nil {
		return fmt.Errorf("connect to bluetooth proxy %s: %w", h.opts.Address, err)
	}
	mac := esphome.FormatMAC(h.address)

	// The proxy needs the address type of the device, which its
	// advertisements carry. A device that does not advertise, because it
	// is still connected elsewhere, is tried as a public address.
	waitCtx, waitCancel := context.WithTimeout(ctx, bleAdvertisementWait)
	addressType, err := client.AddressType(waitCtx, h.address)
	waitCancel()
	if err != nil && ctx.Err() == nil && client.Err() == nil {
		addressType, err = 0, nil
	}
	if err != nil {
		release()
		return err
	}

	peripheral, err := client.Connect(ctx, h.address, addressType)
	if err != nil {
		release()
		return fmt.Errorf("connect to %s through %s: %w", mac, h.opts.Address, err)
	}
	fail := func(err error) error {
		peripheral.Disconnect()
		release()
		return fmt.Errorf("%s: %w", mac, err)
	}
	services, err := peripheral.Services(ctx)
	if err != nil {
		return fail(err)
	}
	notify, ok := esphome.FindCharacteristic(services, h.notifyUUID)
	if !ok {
		return fail(fmt.Errorf("characteristic %s not found", h.notifyUUID))
	}
	write, ok := esphome.FindCharacteristic(services, h.writeUUID)
	if !ok {
		return fail(fmt.Errorf("characteristic %s not found", h.writeUUID))
	}
	frames := newFrameQueue()
	if err := peripheral.Subscribe(ctx, notify, frames.push); err != nil {
		return fail(err)
	}

	h.release = release
	h.peripheral = peripheral
	h.write = write
	h.withResp = write.Properties&propertyWriteWithoutResponse == 0 && write.Properties&propertyWrite != 0
	h.frames = frames
	return nil
}

func (h *bleClientHandler) closeLocked() {
	if h.peripheral != nil {
		h.peripheral.Disconnect()
		h.peripheral = nil
	}
	if h.release != nil {
		h.release()
		h.release = nil
	}
	h.frames = nil
}

func (h *bleClientHandler) Send(request []byte) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if err := h.connectLocked(); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(h.timeout)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	// Drop what a late answer to an earlier request left behind.
	h.frames.reset()
	if err := h.writeLocked(ctx, request); err != nil {
		return nil, err
	}
	// The device may notify other clients' answers too: only the one that
	// matches this request is taken.
	response, err := h.frames.awaitResponse(ctx, request, h.peripheral.Done())
	if errors.Is(err, errBLEDisconnected) {
		h.closeLocked()
	}
	// A timeout leaves the link up: the device may only have missed this
	// request.
	return response, err
}

// writeLocked sends data over the open link, and drops the link on failure.
func (h *bleClientHandler) writeLocked(ctx context.Context, data []byte) error {
	err := h.peripheral.Write(ctx, h.write.Handle, data, h.withResp)
	if err != nil {
		h.closeLocked()
	}
	return err
}

func (h *bleClientHandler) writeBytes(data []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.connectLocked(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), h.timeout)
	defer cancel()
	return h.writeLocked(ctx, data)
}

func (h *bleClientHandler) incoming() (*frameQueue, <-chan struct{}) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.peripheral == nil {
		return nil, nil
	}
	return h.frames, h.peripheral.Done()
}

// errBLETimeout reports a response that did not arrive in time.
var errBLETimeout = errors.New("modbus: bluetooth response timeout")
