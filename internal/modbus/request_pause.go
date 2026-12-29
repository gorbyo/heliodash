// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbus

import (
	"time"

	gomodbus "github.com/goburrow/modbus"
)

// pacedClient sends a request only once the pause since the latest exchange on
// the bus, of any device, is over. It covers the requests HelioDash makes.
type pacedClient struct {
	gomodbus.Client
	bus   *Bus
	pause time.Duration
}

// pacedLocked returns client with the pause before each request. mu must be
// held, here and while the client is used.
func (b *Bus) pacedLocked(client gomodbus.Client, pause time.Duration) gomodbus.Client {
	return &pacedClient{Client: client, bus: b, pause: pause}
}

// restLocked waits until pause has passed since the latest exchange. mu must be
// held.
func (b *Bus) restLocked(pause time.Duration) {
	if pause > 0 && !b.lastExchange.IsZero() {
		time.Sleep(time.Until(b.lastExchange.Add(pause)))
	}
}

func (c *pacedClient) exchange(send func() ([]byte, error)) ([]byte, error) {
	c.bus.restLocked(c.pause)
	defer func() { c.bus.lastExchange = time.Now() }()
	return send()
}

func (c *pacedClient) ReadHoldingRegisters(address, quantity uint16) ([]byte, error) {
	return c.exchange(func() ([]byte, error) { return c.Client.ReadHoldingRegisters(address, quantity) })
}

func (c *pacedClient) ReadInputRegisters(address, quantity uint16) ([]byte, error) {
	return c.exchange(func() ([]byte, error) { return c.Client.ReadInputRegisters(address, quantity) })
}

func (c *pacedClient) WriteSingleRegister(address, value uint16) ([]byte, error) {
	return c.exchange(func() ([]byte, error) { return c.Client.WriteSingleRegister(address, value) })
}

func (c *pacedClient) WriteMultipleRegisters(address, quantity uint16, value []byte) ([]byte, error) {
	return c.exchange(func() ([]byte, error) { return c.Client.WriteMultipleRegisters(address, quantity, value) })
}
