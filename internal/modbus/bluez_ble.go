package modbus

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/gorbyo/solargo/internal/config"
	"github.com/gorbyo/solargo/internal/esphome"
)

const (
	bluezService       = "org.bluez"
	bluezAdapter       = "org.bluez.Adapter1"
	bluezDevice        = "org.bluez.Device1"
	bluezGattChar      = "org.bluez.GattCharacteristic1"
	dbusProperties     = "org.freedesktop.DBus.Properties"
	dbusObjectManager  = "org.freedesktop.DBus.ObjectManager"
	bluezDiscoveryWait = 20 * time.Second
)

// bluezClientHandler sends Modbus RTU frames to a BLE device, such as a
// Seplos BMS V3, through the host's own Bluetooth adapter and BlueZ, over
// the system D-Bus: requests are written to one characteristic and answers
// arrive as notifications of another.
//
// A device may serve more than one client at a time and notify each of
// them of every answer, so an answer is taken only when its slave,
// function, length and CRC match the request; anything else is dropped.
type bluezClientHandler struct {
	rtuPackager
	adapter    string
	address    string
	notifyUUID string
	writeUUID  string
	timeout    time.Duration

	mu         sync.Mutex
	conn       *dbus.Conn
	devicePath dbus.ObjectPath
	notifyPath dbus.ObjectPath
	writePath  dbus.ObjectPath
	writeType  string
	frames     *frameQueue
	done       chan struct{}
}

func newBlueZClientHandler(serial config.SerialConfig, slaveID byte) (*bluezClientHandler, error) {
	adapter, ok := config.BlueZAdapter(serial.Port)
	if !ok {
		return nil, errors.New("bluez_ble needs the adapter as the port, such as hci0")
	}
	mac, err := esphome.ParseMAC(serial.BLEAddress)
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
	h := &bluezClientHandler{
		adapter:    adapter,
		address:    formatMAC(mac),
		notifyUUID: fullUUID(notifyUUID),
		writeUUID:  fullUUID(writeUUID),
		timeout:    serial.Timeout.Duration,
	}
	h.slaveID = slaveID
	return h, nil
}

// fullUUID writes a UUID in the 128-bit form BlueZ reports.
func fullUUID(u esphome.UUID) string {
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", u[0]>>32, (u[0]>>16)&0xFFFF, u[0]&0xFFFF, u[1]>>48, u[1]&0xFFFFFFFFFFFF)
}

func formatMAC(mac uint64) string {
	parts := make([]string, 6)
	for i := range parts {
		parts[i] = fmt.Sprintf("%02X", byte(mac>>(8*(5-i))))
	}
	return strings.Join(parts, ":")
}

func (h *bluezClientHandler) Connect() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.connectLocked()
}

// setTimeout changes how long the following requests wait for an answer.
func (h *bluezClientHandler) setTimeout(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.timeout = d
}

func (h *bluezClientHandler) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closeLocked()
	return nil
}

func (h *bluezClientHandler) connectLocked() error {
	if h.conn != nil {
		select {
		case <-h.done:
			h.closeLocked()
		default:
			return nil
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), bleConnectTimeout)
	defer cancel()

	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return fmt.Errorf("bluez: system D-Bus: %w (in a container, mount /run/dbus)", err)
	}
	fail := func(err error) error {
		conn.Close()
		return fmt.Errorf("bluez %s %s: %w", h.adapter, h.address, err)
	}

	adapterPath := dbus.ObjectPath("/org/bluez/" + h.adapter)
	adapter := conn.Object(bluezService, adapterPath)
	powered, err := adapter.GetProperty(bluezAdapter + ".Powered")
	if err != nil {
		return fail(fmt.Errorf("adapter not found: %w", err))
	}
	if on, _ := powered.Value().(bool); !on {
		if err := adapter.SetProperty(bluezAdapter+".Powered", dbus.MakeVariant(true)); err != nil {
			return fail(fmt.Errorf("adapter is off and cannot be powered on, check rfkill: %w", err))
		}
	}

	devicePath := dbus.ObjectPath(string(adapterPath) + "/dev_" + strings.ReplaceAll(h.address, ":", "_"))
	device := conn.Object(bluezService, devicePath)
	if err := discover(ctx, adapter, device); err != nil {
		return fail(err)
	}

	done := make(chan struct{})
	frames := newFrameQueue()
	if err := conn.AddMatchSignal(
		dbus.WithMatchInterface(dbusProperties),
		dbus.WithMatchMember("PropertiesChanged"),
		dbus.WithMatchPathNamespace(devicePath),
	); err != nil {
		return fail(err)
	}
	signals := make(chan *dbus.Signal, 64)
	conn.Signal(signals)

	if err := device.CallWithContext(ctx, bluezDevice+".Connect", 0).Err; err != nil {
		return fail(fmt.Errorf("connect: %w", err))
	}
	if err := waitServicesResolved(ctx, device); err != nil {
		device.Call(bluezDevice+".Disconnect", 0)
		return fail(err)
	}
	notifyPath, writePath, writeType, err := h.findCharacteristics(ctx, conn, devicePath)
	if err != nil {
		device.Call(bluezDevice+".Disconnect", 0)
		return fail(err)
	}

	go func() {
		defer close(done)
		for signal := range signals {
			if len(signal.Body) < 2 {
				continue
			}
			changed, _ := signal.Body[1].(map[string]dbus.Variant)
			switch signal.Path {
			case notifyPath:
				if value, ok := changed["Value"]; ok {
					if data, ok := value.Value().([]byte); ok {
						frames.push(data)
					}
				}
			case devicePath:
				if value, ok := changed["Connected"]; ok {
					if connected, _ := value.Value().(bool); !connected {
						return
					}
				}
			}
		}
	}()

	if err := conn.Object(bluezService, notifyPath).CallWithContext(ctx, bluezGattChar+".StartNotify", 0).Err; err != nil {
		device.Call(bluezDevice+".Disconnect", 0)
		conn.Close()
		<-done
		return fmt.Errorf("bluez %s %s: start notify: %w", h.adapter, h.address, err)
	}

	h.conn, h.devicePath, h.notifyPath, h.writePath, h.writeType = conn, devicePath, notifyPath, writePath, writeType
	h.frames, h.done = frames, done
	return nil
}

// discover makes sure BlueZ knows the device, scanning for it when it is
// not in its cache.
func discover(ctx context.Context, adapter, device dbus.BusObject) error {
	if _, err := device.GetProperty(bluezDevice + ".Address"); err == nil {
		return nil
	}
	filter := map[string]dbus.Variant{"Transport": dbus.MakeVariant("le")}
	if err := adapter.CallWithContext(ctx, bluezAdapter+".SetDiscoveryFilter", 0, filter).Err; err != nil {
		return fmt.Errorf("discovery filter: %w", err)
	}
	if err := adapter.CallWithContext(ctx, bluezAdapter+".StartDiscovery", 0).Err; err != nil {
		return fmt.Errorf("start discovery: %w", err)
	}
	defer adapter.Call(bluezAdapter+".StopDiscovery", 0)

	deadline := time.Now().Add(bluezDiscoveryWait)
	for time.Now().Before(deadline) {
		if _, err := device.GetProperty(bluezDevice + ".Address"); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return fmt.Errorf("device not found in %s of scanning", bluezDiscoveryWait)
}

func waitServicesResolved(ctx context.Context, device dbus.BusObject) error {
	for {
		value, err := device.GetProperty(bluezDevice + ".ServicesResolved")
		if err == nil {
			if resolved, _ := value.Value().(bool); resolved {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return errors.New("services were not resolved in time")
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// findCharacteristics returns the notify and write characteristics of the
// device and the write type its flags allow.
func (h *bluezClientHandler) findCharacteristics(ctx context.Context, conn *dbus.Conn, devicePath dbus.ObjectPath) (dbus.ObjectPath, dbus.ObjectPath, string, error) {
	var objects map[dbus.ObjectPath]map[string]map[string]dbus.Variant
	if err := conn.Object(bluezService, "/").CallWithContext(ctx, dbusObjectManager+".GetManagedObjects", 0).Store(&objects); err != nil {
		return "", "", "", err
	}
	var notifyPath, writePath dbus.ObjectPath
	var writeFlags []string
	for path, interfaces := range objects {
		characteristic, ok := interfaces[bluezGattChar]
		if !ok || !strings.HasPrefix(string(path), string(devicePath)+"/") {
			continue
		}
		uuid, _ := characteristic["UUID"].Value().(string)
		switch strings.ToLower(uuid) {
		case h.notifyUUID:
			notifyPath = path
		case h.writeUUID:
			writePath = path
			writeFlags, _ = characteristic["Flags"].Value().([]string)
		}
	}
	if notifyPath == "" {
		return "", "", "", fmt.Errorf("characteristic %s not found", h.notifyUUID)
	}
	if writePath == "" {
		return "", "", "", fmt.Errorf("characteristic %s not found", h.writeUUID)
	}
	return notifyPath, writePath, bluezWriteType(writeFlags), nil
}

// bluezWriteType prefers a write without response, as the ESPHome
// transport does, when the characteristic allows it.
func bluezWriteType(flags []string) string {
	for _, flag := range flags {
		if flag == "write-without-response" {
			return "command"
		}
	}
	return "request"
}

func (h *bluezClientHandler) closeLocked() {
	if h.conn == nil {
		return
	}
	h.conn.Object(bluezService, h.notifyPath).Call(bluezGattChar+".StopNotify", 0)
	h.conn.Object(bluezService, h.devicePath).Call(bluezDevice+".Disconnect", 0)
	h.conn.Close()
	<-h.done
	h.conn = nil
	h.frames = nil
	h.done = nil
}

func (h *bluezClientHandler) Send(request []byte) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if err := h.connectLocked(); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(h.timeout)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	h.frames.reset()
	options := map[string]dbus.Variant{"type": dbus.MakeVariant(h.writeType)}
	if err := h.conn.Object(bluezService, h.writePath).CallWithContext(ctx, bluezGattChar+".WriteValue", 0, request, options).Err; err != nil {
		h.closeLocked()
		return nil, fmt.Errorf("bluez write: %w", err)
	}
	response, err := h.frames.awaitResponse(ctx, request, h.done)
	if errors.Is(err, errBLEDisconnected) {
		h.closeLocked()
	}
	return response, err
}

var errBLEDisconnected = errors.New("modbus: bluetooth device disconnected")

// frameQueue holds the notifications of a characteristic, each one an
// answer or a piece of one.
type frameQueue struct {
	mu     sync.Mutex
	chunks [][]byte
	signal chan struct{}
}

func newFrameQueue() *frameQueue {
	return &frameQueue{signal: make(chan struct{}, 1)}
}

func (q *frameQueue) push(data []byte) {
	q.mu.Lock()
	q.chunks = append(q.chunks, append([]byte(nil), data...))
	q.mu.Unlock()
	select {
	case q.signal <- struct{}{}:
	default:
	}
}

// reset drops what answers to earlier requests left behind.
func (q *frameQueue) reset() {
	q.mu.Lock()
	q.chunks = nil
	q.mu.Unlock()
	select {
	case <-q.signal:
	default:
	}
}

func (q *frameQueue) next(ctx context.Context, done <-chan struct{}) ([]byte, error) {
	for {
		q.mu.Lock()
		if len(q.chunks) > 0 {
			chunk := q.chunks[0]
			q.chunks = q.chunks[1:]
			q.mu.Unlock()
			return chunk, nil
		}
		q.mu.Unlock()
		select {
		case <-q.signal:
		case <-ctx.Done():
			return nil, errBLETimeout
		case <-done:
			return nil, errBLEDisconnected
		}
	}
}

// awaitResponse returns the first answer that matches request: same slave
// and function, or its exception, the length the request implies and a
// valid CRC. An answer split over several notifications is joined.
func (q *frameQueue) awaitResponse(ctx context.Context, request []byte, done <-chan struct{}) ([]byte, error) {
	slave, function := request[0], request[1]
	for {
		frame, err := q.next(ctx, done)
		if err != nil {
			return nil, err
		}
		if len(frame) < 2 || frame[0] != slave || (frame[1] != function && frame[1] != function|0x80) {
			continue
		}
		want := rtuResponseLength(request)
		if frame[1] != function {
			want = rtuExceptionFrameSize
		}
		for len(frame) < want {
			more, err := q.next(ctx, done)
			if err != nil {
				return nil, err
			}
			frame = append(frame, more...)
		}
		if len(frame) != want || frameCRC(frame) != calculateCRC(frame[:len(frame)-2]) {
			continue
		}
		return frame, nil
	}
}
