// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package esphome_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/esphome"
	"github.com/gorbyo/heliodash/internal/esphome/esphometest"
)

const device = 0x112233445566

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return c
}

func TestBLERoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name      string
		encrypted bool
		short     bool
		addrType  uint32
	}{
		{name: "plaintext"},
		{name: "encrypted", encrypted: true},
		{name: "short uuids, random address", encrypted: true, short: true, addrType: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := &esphometest.Server{
				Device:      device,
				AddressType: tc.addrType,
				ShortUUIDs:  tc.short,
				OnWrite: func(data []byte) [][]byte {
					reply := append([]byte("re:"), data...)
					return [][]byte{reply[:2], reply[2:]}
				},
			}
			if tc.encrypted {
				srv.Key = esphometest.GenerateKey(t)
			}
			addr := srv.Start(t)

			client, err := esphome.Dial(ctx(t), esphome.Options{Address: addr, Key: srv.Key})
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			if got := client.Info().Name; got != "fakeproxy" {
				t.Fatalf("device name = %q", got)
			}

			addressType, err := client.AddressType(ctx(t), device)
			if err != nil {
				t.Fatal(err)
			}
			if addressType != tc.addrType {
				t.Fatalf("address type = %d, want %d", addressType, tc.addrType)
			}
			p, err := client.Connect(ctx(t), device, addressType)
			if err != nil {
				t.Fatal(err)
			}
			services, err := p.Services(ctx(t))
			if err != nil {
				t.Fatal(err)
			}
			notify, ok := esphome.FindCharacteristic(services, esphome.ShortUUID(0xfff1))
			if !ok {
				t.Fatalf("fff1 not found in %+v", services)
			}
			write, ok := esphome.FindCharacteristic(services, esphome.ShortUUID(0xfff2))
			if !ok || write.Handle != esphometest.WriteHandle {
				t.Fatalf("fff2 not found in %+v", services)
			}

			got := make(chan []byte, 4)
			if err := p.Subscribe(ctx(t), notify, func(b []byte) { got <- append([]byte(nil), b...) }); err != nil {
				t.Fatal(err)
			}
			if !srv.NotificationsEnabled() {
				t.Fatal("the client did not write the CCCD")
			}
			if err := p.Write(ctx(t), write.Handle, []byte("hello"), false); err != nil {
				t.Fatal(err)
			}
			var joined []byte
			for len(joined) < len("re:hello") {
				select {
				case b := <-got:
					joined = append(joined, b...)
				case <-time.After(2 * time.Second):
					t.Fatalf("notifications so far %q", joined)
				}
			}
			if !bytes.Equal(joined, []byte("re:hello")) {
				t.Fatalf("notifications = %q", joined)
			}
			p.Disconnect()
			select {
			case <-p.Done():
			default:
				t.Fatal("peripheral not done after Disconnect")
			}
		})
	}
}

func TestDialWrongKey(t *testing.T) {
	srv := &esphometest.Server{Key: esphometest.GenerateKey(t), Device: device}
	addr := srv.Start(t)
	_, err := esphome.Dial(ctx(t), esphome.Options{Address: addr, Key: esphometest.GenerateKey(t)})
	if !errors.Is(err, esphome.ErrInvalidKey) {
		t.Fatalf("err = %v, want ErrInvalidKey", err)
	}
}

func TestDialPlaintextToEncrypted(t *testing.T) {
	srv := &esphometest.Server{Key: esphometest.GenerateKey(t), Device: device}
	addr := srv.Start(t)
	if _, err := esphome.Dial(ctx(t), esphome.Options{Address: addr}); err == nil {
		t.Fatal("expected an error")
	}
}

func TestConnectNeedsRemoteCaching(t *testing.T) {
	srv := &esphometest.Server{Device: device, Features: 1 << 1}
	addr := srv.Start(t)
	client, err := esphome.Dial(ctx(t), esphome.Options{Address: addr})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := client.Connect(ctx(t), device, 0); err == nil {
		t.Fatal("expected an error without remote caching")
	}
}

func TestAcquireSharesConnection(t *testing.T) {
	srv := &esphometest.Server{Device: device}
	addr := srv.Start(t)
	a, releaseA, err := esphome.Acquire(ctx(t), esphome.Options{Address: addr})
	if err != nil {
		t.Fatal(err)
	}
	b, releaseB, err := esphome.Acquire(ctx(t), esphome.Options{Address: addr})
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatal("two connections to one proxy")
	}
	releaseA()
	select {
	case <-a.Done():
		t.Fatal("closed while still in use")
	default:
	}
	releaseB()
	select {
	case <-a.Done():
	case <-time.After(time.Second):
		t.Fatal("not closed after the last release")
	}
}

func TestParseMACAndUUID(t *testing.T) {
	mac, err := esphome.ParseMAC("11:22:33:44:55:66")
	if err != nil || mac != device {
		t.Fatalf("ParseMAC = %x, %v", mac, err)
	}
	if got := esphome.FormatMAC(mac); got != "11:22:33:44:55:66" {
		t.Fatalf("FormatMAC = %s", got)
	}
	if _, err := esphome.ParseMAC("11:22:33"); err == nil {
		t.Fatal("short address accepted")
	}
	full, err := esphome.ParseUUID("0000FFF1-0000-1000-8000-00805F9B34FB")
	if err != nil {
		t.Fatal(err)
	}
	short, err := esphome.ParseUUID("fff1")
	if err != nil || short != full {
		t.Fatalf("ParseUUID short = %v, full = %v, %v", short, full, err)
	}
	if short.String() != "fff1" {
		t.Fatalf("String = %s", short)
	}
}
