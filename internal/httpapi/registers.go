// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gorbyo/heliodash/internal/modbus"
	"github.com/gorbyo/heliodash/internal/registers"
)

// maxRegistersRead is the most registers one request may read.
const maxRegistersRead = 64

// RegisterReader reads registers of a device that need not be in its
// profile.
type RegisterReader interface {
	ReadRegisters(device string, table registers.Table, address, count uint16) (RegisterReading, error)
}

// RegisterReading is what a device answered: the words from Address on, and
// the points of its profile among them.
type RegisterReading struct {
	ReadAt  time.Time    `json:"readAt"`
	Address uint16       `json:"address"`
	Words   []uint16     `json:"words"`
	Points  []KnownPoint `json:"points"`
}

// KnownPoint is a point of the profile. Rendered is empty when not all of
// its registers were read.
type KnownPoint struct {
	Address  uint16 `json:"address"`
	Count    uint16 `json:"count"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Rendered string `json:"rendered,omitempty"`
	Unit     string `json:"unit,omitempty"`
}

// WithRegisterReader serves the register reader from r.
func (h *Handler) WithRegisterReader(r RegisterReader) *Handler {
	h.registerReader = r
	return h
}

// readFailures say in plain words why registers could not be read.
var readFailures = map[modbus.ReadFailure]struct {
	status int
	text   string
}{
	modbus.NotConnected: {http.StatusBadGateway, "The device cannot be reached: check its power, the cable or the network."},
	modbus.NoAnswer:     {http.StatusGatewayTimeout, "The device did not answer. Some devices are silent when they do not have a register; try another address."},
	modbus.NoRegister:   {http.StatusUnprocessableEntity, "The device does not have this register, or not all of the range. Try fewer registers."},
	modbus.NoTable:      {http.StatusUnprocessableEntity, "The device does not have registers of this kind."},
	modbus.Refused:      {http.StatusBadGateway, "The device refused the request. It may be busy; try again."},
}

// handleReadRegisters serves GET /api/v1/registers with the parameters
// device, address, count and table. It is the owner's, since guestPaths does
// not have it, and works in the information mode too.
func (h *Handler) handleReadRegisters(w http.ResponseWriter, r *http.Request) {
	if h.registerReader == nil {
		writeError(w, http.StatusNotFound, "registers cannot be read")
		return
	}
	query := r.URL.Query()
	address, err := strconv.ParseUint(query.Get("address"), 0, 16)
	if err != nil {
		writeError(w, http.StatusBadRequest, "The address must be from 0 to 65535 (0xFFFF).")
		return
	}
	count, err := strconv.ParseUint(query.Get("count"), 10, 16)
	if err != nil || count < 1 || count > maxRegistersRead {
		writeError(w, http.StatusBadRequest, "The number of registers must be from 1 to 64.")
		return
	}
	if address+count > 1<<16 {
		writeError(w, http.StatusBadRequest, "The range goes past the last register, 65535 (0xFFFF).")
		return
	}
	table := registers.Table(query.Get("table"))
	switch table {
	case "":
		table = registers.TableHolding
	case registers.TableHolding, registers.TableInput:
	default:
		writeError(w, http.StatusBadRequest, "table must be holding or input")
		return
	}

	reading, err := h.registerReader.ReadRegisters(query.Get("device"), table, uint16(address), uint16(count))
	var failure *modbus.ReadError
	switch {
	case errors.As(err, &failure):
		known := readFailures[failure.Failure]
		if failure.Failure == modbus.NoRegister && count == 1 {
			known.text = "The device does not have this register."
		}
		writeJSON(w, known.status, map[string]string{"error": known.text, "detail": failure.Error()})
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeJSON(w, http.StatusOK, reading)
	}
}
