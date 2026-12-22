// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package esphome

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"

	"github.com/flynn/noise"
)

// ErrInvalidKey reports that the device rejected the encryption key.
var ErrInvalidKey = errors.New("esphome: invalid encryption key")

// ErrEncryptionRequired reports that the device expects an encrypted
// connection but no key is configured.
var ErrEncryptionRequired = errors.New("esphome: the device requires an encryption key")

const (
	preamblePlain = 0x00
	preambleNoise = 0x01

	noiseProtocol = 0x01
	maxFrameSize  = 65535
	noiseTagSize  = 16
)

var noisePrologue = []byte("NoiseAPIInit\x00\x00")

// framer reads and writes API messages, each a message type and its
// protobuf payload, over one connection.
type framer interface {
	readMessage() (uint32, []byte, error)
	writeMessage(msgType uint32, data []byte) error
}

// DecodeKey decodes an API encryption key as ESPHome shows it: 32 bytes in
// base64.
func DecodeKey(key string) ([]byte, error) {
	psk, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		return nil, fmt.Errorf("esphome: encryption key is not base64: %w", err)
	}
	if len(psk) != 32 {
		return nil, fmt.Errorf("esphome: encryption key must be 32 bytes, got %d", len(psk))
	}
	return psk, nil
}

// plainFramer is the unencrypted protocol: a zero byte, the payload length
// and the message type as varints, then the payload.
type plainFramer struct {
	r  *bufio.Reader
	w  io.Writer
	mu sync.Mutex
}

func newPlainFramer(conn net.Conn) *plainFramer {
	return &plainFramer{r: bufio.NewReader(conn), w: conn}
}

func (f *plainFramer) readMessage() (uint32, []byte, error) {
	preamble, err := f.r.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	if preamble == preambleNoise {
		return 0, nil, ErrEncryptionRequired
	}
	if preamble != preamblePlain {
		return 0, nil, fmt.Errorf("esphome: unexpected preamble 0x%02x", preamble)
	}
	length, err := binary.ReadUvarint(f.r)
	if err != nil {
		return 0, nil, err
	}
	msgType, err := binary.ReadUvarint(f.r)
	if err != nil {
		return 0, nil, err
	}
	if length > maxFrameSize {
		return 0, nil, fmt.Errorf("esphome: message of %d bytes is too long", length)
	}
	data := make([]byte, length)
	if _, err := io.ReadFull(f.r, data); err != nil {
		return 0, nil, err
	}
	return uint32(msgType), data, nil
}

func (f *plainFramer) writeMessage(msgType uint32, data []byte) error {
	frame := make([]byte, 0, len(data)+11)
	frame = append(frame, preamblePlain)
	frame = binary.AppendUvarint(frame, uint64(len(data)))
	frame = binary.AppendUvarint(frame, uint64(msgType))
	frame = append(frame, data...)
	f.mu.Lock()
	defer f.mu.Unlock()
	_, err := f.w.Write(frame)
	return err
}

// noiseFramer is the encrypted protocol, Noise_NNpsk0_25519_ChaChaPoly_SHA256.
// Each frame is 0x01, the length as two big-endian bytes and the payload.
// After the handshake a payload decrypts to the message type and length as
// two big-endian bytes each, then the protobuf message.
type noiseFramer struct {
	r  *bufio.Reader
	w  io.Writer
	mu sync.Mutex

	send *noise.CipherState
	recv *noise.CipherState

	// ServerName is the device name the server sent in its hello.
	serverName string
}

var noiseSuite = noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256)

// newNoiseFramer runs the client side of the handshake on conn.
func newNoiseFramer(conn net.Conn, psk []byte) (*noiseFramer, error) {
	f := &noiseFramer{r: bufio.NewReader(conn), w: conn}
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite:           noiseSuite,
		Pattern:               noise.HandshakeNN,
		Initiator:             true,
		Prologue:              noisePrologue,
		PresharedKey:          psk,
		PresharedKeyPlacement: 0,
	})
	if err != nil {
		return nil, fmt.Errorf("esphome: noise: %w", err)
	}
	first, _, _, err := hs.WriteMessage(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("esphome: noise: %w", err)
	}

	// An empty hello frame, then the first handshake message behind a zero
	// byte.
	hello := []byte{preambleNoise, 0, 0}
	payload := append([]byte{0}, first...)
	if _, err := f.w.Write(append(hello, frameHeader(len(payload))...)); err != nil {
		return nil, err
	}
	if _, err := f.w.Write(payload); err != nil {
		return nil, err
	}

	serverHello, err := f.readFrame()
	if err != nil {
		return nil, fmt.Errorf("esphome: read server hello: %w", err)
	}
	if len(serverHello) == 0 || serverHello[0] != noiseProtocol {
		return nil, errors.New("esphome: the device does not support the encryption this client uses")
	}
	if rest := serverHello[1:]; len(rest) > 0 {
		if i := indexByte(rest, 0); i >= 0 {
			f.serverName = string(rest[:i])
		}
	}

	reply, err := f.readFrame()
	if err != nil {
		return nil, fmt.Errorf("esphome: read handshake: %w", err)
	}
	if len(reply) == 0 {
		return nil, errors.New("esphome: empty handshake reply")
	}
	if reply[0] != 0 {
		reason := string(reply[1:])
		if reason == "Handshake MAC failure" {
			return nil, ErrInvalidKey
		}
		return nil, fmt.Errorf("esphome: handshake failed: %s", reason)
	}
	_, send, recv, err := hs.ReadMessage(nil, reply[1:])
	if err != nil {
		return nil, ErrInvalidKey
	}
	if send == nil || recv == nil {
		return nil, errors.New("esphome: handshake did not complete")
	}
	f.send, f.recv = send, recv
	return f, nil
}

func frameHeader(length int) []byte {
	return []byte{preambleNoise, byte(length >> 8), byte(length)}
}

func (f *noiseFramer) readFrame() ([]byte, error) {
	var header [3]byte
	if _, err := io.ReadFull(f.r, header[:]); err != nil {
		return nil, err
	}
	if header[0] != preambleNoise {
		if header[0] == preamblePlain {
			return nil, errors.New("esphome: the device does not use encryption; remove the encryption key")
		}
		return nil, fmt.Errorf("esphome: unexpected preamble 0x%02x", header[0])
	}
	frame := make([]byte, int(header[1])<<8|int(header[2]))
	if _, err := io.ReadFull(f.r, frame); err != nil {
		return nil, err
	}
	return frame, nil
}

func (f *noiseFramer) readMessage() (uint32, []byte, error) {
	frame, err := f.readFrame()
	if err != nil {
		return 0, nil, err
	}
	msg, err := f.recv.Decrypt(nil, nil, frame)
	if err != nil {
		return 0, nil, fmt.Errorf("esphome: decrypt: %w", err)
	}
	if len(msg) < 4 {
		return 0, nil, fmt.Errorf("esphome: decrypted message of %d bytes is too short", len(msg))
	}
	return uint32(binary.BigEndian.Uint16(msg)), msg[4:], nil
}

func (f *noiseFramer) writeMessage(msgType uint32, data []byte) error {
	if len(data)+4+noiseTagSize > maxFrameSize {
		return fmt.Errorf("esphome: message of %d bytes is too long", len(data))
	}
	plain := make([]byte, 4, 4+len(data))
	binary.BigEndian.PutUint16(plain, uint16(msgType))
	binary.BigEndian.PutUint16(plain[2:], uint16(len(data)))
	plain = append(plain, data...)

	f.mu.Lock()
	defer f.mu.Unlock()
	sealed, err := f.send.Encrypt(nil, nil, plain)
	if err != nil {
		return err
	}
	_, err = f.w.Write(append(frameHeader(len(sealed)), sealed...))
	return err
}

func indexByte(b []byte, c byte) int {
	for i, v := range b {
		if v == c {
			return i
		}
	}
	return -1
}
