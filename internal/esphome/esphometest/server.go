// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package esphometest runs a fake ESPHome Bluetooth proxy for tests: one
// BLE device with a notify and a write characteristic, fff1 and fff2 unless
// set, in service fff0.
package esphometest

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"testing"

	"github.com/flynn/noise"
	"google.golang.org/protobuf/encoding/protowire"
)

// GATT handles of the fake device.
const (
	ServiceHandle = 10
	NotifyHandle  = 12
	CCCDHandle    = 13
	WriteHandle   = 15
)

// Proxy feature flags: active connections and remote caching.
const DefaultFeatures = 1<<1 | 1<<2

// Server is a fake proxy listening on a local port.
type Server struct {
	// Key is the encryption key in base64; empty serves unencrypted.
	Key string
	// Device is the Bluetooth address of the fake device.
	Device uint64
	// AddressType is advertised for the device.
	AddressType uint32
	// Features are the proxy feature flags.
	Features uint32
	// ShortUUIDs sends 16-bit UUIDs in the short_uuid fields.
	ShortUUIDs bool
	// NotifyUUID and WriteUUID are the characteristics, 0 for fff1 and fff2.
	NotifyUUID, WriteUUID uint64
	// OnWrite answers a write to the write characteristic with the
	// notifications to send back, each one notification.
	OnWrite func(data []byte) [][]byte

	listener net.Listener
	t        testing.TB

	mu          sync.Mutex
	connects    int
	cccdEnabled bool
	writes      [][]byte
}

// Start listens on a local port and serves until the test ends.
func (s *Server) Start(t testing.TB) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.listener = l
	s.t = t
	if s.NotifyUUID == 0 {
		s.NotifyUUID = 0xfff1
	}
	if s.WriteUUID == 0 {
		s.WriteUUID = 0xfff2
	}
	if s.Features == 0 {
		s.Features = DefaultFeatures
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(conn)
		}
	}()
	return l.Addr().String()
}

// GenerateKey returns a random API key in base64.
func GenerateKey(t testing.TB) string {
	t.Helper()
	kp, err := noise.DH25519.GenerateKeypair(nil)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(kp.Private)
}

// Connects counts the BLE connection requests.
func (s *Server) Connects() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.connects
}

// NotificationsEnabled reports whether the client wrote the CCCD.
func (s *Server) NotificationsEnabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cccdEnabled
}

// Writes returns the data written to the write characteristic.
func (s *Server) Writes() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]byte(nil), s.writes...)
}

type serverConn struct {
	r    *bufio.Reader
	conn net.Conn
	mu   sync.Mutex
	send *noise.CipherState
	recv *noise.CipherState
}

func (s *Server) serve(conn net.Conn) {
	defer conn.Close()
	c := &serverConn{r: bufio.NewReader(conn), conn: conn}
	if s.Key != "" {
		if err := c.handshake(s.Key); err != nil {
			return
		}
	}
	for {
		msgType, data, err := c.read()
		if err != nil {
			return
		}
		if err := s.handle(c, msgType, data); err != nil {
			return
		}
	}
}

func (c *serverConn) handshake(key string) error {
	psk, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		return err
	}
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite:   noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256),
		Pattern:       noise.HandshakeNN,
		Prologue:      []byte("NoiseAPIInit\x00\x00"),
		PresharedKey:  psk,
		Initiator:     false,
		Random:        nil,
		PeerStatic:    nil,
		StaticKeypair: noise.DHKey{},
	})
	if err != nil {
		return err
	}
	if hello, err := c.readFrame(); err != nil || len(hello) != 0 {
		return errors.New("bad client hello")
	}
	first, err := c.readFrame()
	if err != nil || len(first) == 0 || first[0] != 0 {
		return errors.New("bad handshake")
	}
	if err := c.writeFrame(append([]byte{0x01}, "fakeproxy\x00AA:BB:CC:DD:EE:FF\x00"...)); err != nil {
		return err
	}
	if _, _, _, err := hs.ReadMessage(nil, first[1:]); err != nil {
		_ = c.writeFrame(append([]byte{0x01}, "Handshake MAC failure"...))
		return err
	}
	reply, recv, send, err := hs.WriteMessage(nil, nil)
	if err != nil {
		return err
	}
	c.send, c.recv = send, recv
	return c.writeFrame(append([]byte{0x00}, reply...))
}

func (c *serverConn) readFrame() ([]byte, error) {
	var header [3]byte
	if _, err := io.ReadFull(c.r, header[:]); err != nil {
		return nil, err
	}
	if header[0] != 0x01 {
		return nil, errors.New("bad preamble")
	}
	frame := make([]byte, int(header[1])<<8|int(header[2]))
	_, err := io.ReadFull(c.r, frame)
	return frame, err
}

func (c *serverConn) writeFrame(payload []byte) error {
	_, err := c.conn.Write(append([]byte{0x01, byte(len(payload) >> 8), byte(len(payload))}, payload...))
	return err
}

func (c *serverConn) read() (uint32, []byte, error) {
	if c.recv == nil {
		preamble, err := c.r.ReadByte()
		if err != nil {
			return 0, nil, err
		}
		if preamble != 0 {
			return 0, nil, errors.New("bad preamble")
		}
		length, err := binary.ReadUvarint(c.r)
		if err != nil {
			return 0, nil, err
		}
		msgType, err := binary.ReadUvarint(c.r)
		if err != nil {
			return 0, nil, err
		}
		data := make([]byte, length)
		_, err = io.ReadFull(c.r, data)
		return uint32(msgType), data, err
	}
	frame, err := c.readFrame()
	if err != nil {
		return 0, nil, err
	}
	plain, err := c.recv.Decrypt(nil, nil, frame)
	if err != nil || len(plain) < 4 {
		return 0, nil, errors.New("bad encrypted frame")
	}
	return uint32(binary.BigEndian.Uint16(plain)), plain[4:], nil
}

func (c *serverConn) write(msgType uint32, data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.send == nil {
		frame := []byte{0}
		frame = binary.AppendUvarint(frame, uint64(len(data)))
		frame = binary.AppendUvarint(frame, uint64(msgType))
		_, err := c.conn.Write(append(frame, data...))
		return err
	}
	plain := []byte{byte(msgType >> 8), byte(msgType), byte(len(data) >> 8), byte(len(data))}
	sealed, err := c.send.Encrypt(nil, nil, append(plain, data...))
	if err != nil {
		return err
	}
	return c.writeFrame(sealed)
}

type msg []byte

func (m msg) uint(num protowire.Number, v uint64) msg {
	m = protowire.AppendTag(m, num, protowire.VarintType)
	return protowire.AppendVarint(m, v)
}

func (m msg) bytes(num protowire.Number, v []byte) msg {
	m = protowire.AppendTag(m, num, protowire.BytesType)
	return protowire.AppendBytes(m, v)
}

// parse reads the varint and bytes fields of a message, the last value of
// each.
func parse(b []byte) (map[protowire.Number]uint64, map[protowire.Number][]byte) {
	nums := map[protowire.Number]uint64{}
	raw := map[protowire.Number][]byte{}
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return nums, raw
		}
		b = b[n:]
		switch typ {
		case protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			nums[num], n = v, m
		case protowire.BytesType:
			v, m := protowire.ConsumeBytes(b)
			raw[num], n = v, m
		default:
			n = protowire.ConsumeFieldValue(num, typ, b)
		}
		if n < 0 {
			return nums, raw
		}
		b = b[n:]
	}
	return nums, raw
}

func (s *Server) uuid(m msg, full, short protowire.Number, uuid uint64) msg {
	if s.ShortUUIDs {
		return m.uint(short, uuid)
	}
	var packed []byte
	packed = protowire.AppendVarint(packed, uuid<<32|0x1000)
	packed = protowire.AppendVarint(packed, 0x800000805F9B34FB)
	return m.bytes(full, packed)
}

func (s *Server) handle(c *serverConn, msgType uint32, data []byte) error {
	nums, raw := parse(data)
	switch msgType {
	case 1: // HelloRequest
		return c.write(2, msg(nil).uint(1, 1).uint(2, 10).bytes(3, []byte("fakeproxy 1.0")).bytes(4, []byte("fakeproxy")))
	case 3, 8: // AuthenticationRequest, PingResponse
		return nil
	case 5: // DisconnectRequest
		_ = c.write(6, nil)
		return io.EOF
	case 9: // DeviceInfoRequest
		return c.write(10, msg(nil).bytes(2, []byte("fakeproxy")).bytes(3, []byte("AA:BB:CC:DD:EE:FF")).
			bytes(4, []byte("2026.12.0")).uint(15, uint64(s.Features)))
	case 66: // SubscribeBluetoothLEAdvertisementsRequest
		adv := msg(nil).uint(1, s.Device+1).uint(3, 0).bytes(4, []byte{2, 1, 6})
		own := msg(nil).uint(1, s.Device).uint(3, uint64(s.AddressType)).bytes(4, []byte{2, 1, 6})
		_ = c.write(7, nil) // a ping the client must answer
		return c.write(93, msg(nil).bytes(1, adv).bytes(1, own))
	case 68: // BluetoothDeviceRequest
		address := nums[1]
		switch nums[2] {
		case 5, 4:
			if address != s.Device || nums[3] == 0 || nums[4] != uint64(s.AddressType) {
				return c.write(69, msg(nil).uint(1, address).uint(4, 133))
			}
			s.mu.Lock()
			s.connects++
			s.mu.Unlock()
			return c.write(69, msg(nil).uint(1, address).uint(2, 1).uint(3, 247))
		case 2:
			return c.write(69, msg(nil).uint(1, address))
		}
	case 70: // BluetoothGATTGetServicesRequest
		cccd := s.uuid(msg(nil), 1, 3, 0x2902).uint(2, CCCDHandle)
		notify := s.uuid(msg(nil), 1, 5, s.NotifyUUID).uint(2, NotifyHandle).uint(3, 0x12).bytes(4, cccd)
		write := s.uuid(msg(nil), 1, 5, s.WriteUUID).uint(2, WriteHandle).uint(3, 0x0E)
		service := s.uuid(msg(nil), 1, 4, 0xfff0).uint(2, ServiceHandle).bytes(3, notify).bytes(3, write)
		if err := c.write(71, msg(nil).uint(1, nums[1]).bytes(2, service)); err != nil {
			return err
		}
		return c.write(72, msg(nil).uint(1, nums[1]))
	case 78: // BluetoothGATTNotifyRequest
		if nums[2] != NotifyHandle {
			return c.write(82, msg(nil).uint(1, nums[1]).uint(2, nums[2]).uint(3, 1))
		}
		return c.write(84, msg(nil).uint(1, nums[1]).uint(2, nums[2]))
	case 77: // BluetoothGATTWriteDescriptorRequest
		if nums[2] == CCCDHandle && len(raw[3]) == 2 && raw[3][0] == 1 {
			s.mu.Lock()
			s.cccdEnabled = true
			s.mu.Unlock()
		}
		return c.write(83, msg(nil).uint(1, nums[1]).uint(2, nums[2]))
	case 75: // BluetoothGATTWriteRequest
		payload := append([]byte(nil), raw[4]...)
		s.mu.Lock()
		s.writes = append(s.writes, payload)
		enabled := s.cccdEnabled
		s.mu.Unlock()
		if nums[3] != 0 {
			if err := c.write(83, msg(nil).uint(1, nums[1]).uint(2, nums[2])); err != nil {
				return err
			}
		}
		if !enabled || s.OnWrite == nil || nums[2] != WriteHandle {
			return nil
		}
		for _, chunk := range s.OnWrite(payload) {
			if err := c.write(79, msg(nil).uint(1, nums[1]).uint(2, NotifyHandle).bytes(3, chunk)); err != nil {
				return err
			}
		}
	}
	return nil
}
