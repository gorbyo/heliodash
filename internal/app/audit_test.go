// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package app

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/batteryruntime"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/inverterclock"
)

// serveRegisters is a Modbus TCP device that keeps what is written to it.
// As an SRNE inverter does, it sets the float and equalizing voltages along
// with the boost voltage.
func serveRegisters(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		regs := map[uint16]uint16{0xE005: 150} // the overvoltage limit, 60 V
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			answerRegisters(conn, regs)
		}
	}()
	return "tcp://" + listener.Addr().String()
}

func answerRegisters(conn net.Conn, regs map[uint16]uint16) {
	defer conn.Close()
	for {
		header := make([]byte, 7)
		if _, err := io.ReadFull(conn, header); err != nil {
			return
		}
		pdu := make([]byte, int(binary.BigEndian.Uint16(header[4:6]))-1)
		if _, err := io.ReadFull(conn, pdu); err != nil {
			return
		}
		address, value := binary.BigEndian.Uint16(pdu[1:3]), binary.BigEndian.Uint16(pdu[3:5])
		answer := pdu
		switch pdu[0] {
		case 3:
			answer = []byte{3, byte(value * 2)}
			for i := range value {
				answer = binary.BigEndian.AppendUint16(answer, regs[address+i])
			}
		case 16:
			for i := range value {
				regs[address+i] = binary.BigEndian.Uint16(pdu[6+2*i:])
			}
			answer = pdu[:5]
		case 6:
			regs[address] = value
			if address == 0xE008 {
				regs[0xE009], regs[0xE007] = value, value
			}
		}
		binary.BigEndian.PutUint16(header[4:6], uint16(len(answer)+1))
		if _, err := conn.Write(append(header, answer...)); err != nil {
			return
		}
	}
}

func auditTestApp(t *testing.T, dir string) *App {
	t.Helper()
	store, err := history.Open(filepath.Join(dir, "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	cfg := config.Default()
	cfg.Mode = config.ModeFull
	bus := &cfg.Buses[0]
	bus.ID, bus.Port, bus.NetworkProtocol = "main", serveRegisters(t), string(config.ConnectionModeModbusTCP)
	cfg.Devices = []config.DeviceConfig{{ID: "inverter", Name: "Inverter", Bus: "main", SlaveID: 1, Profile: "srne/asp"}}
	drivers, err := openDrivers(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{history: store, configPath: filepath.Join(dir, "config.yaml"), batteryRuntime: batteryruntime.New(), cfg: cfg}
	a.reconcileLocked(cfg, drivers)
	t.Cleanup(a.shutdownDevices)
	return a
}

// changesOf returns the audit log, the oldest first.
func changesOf(t *testing.T, a *App) []history.Change {
	t.Helper()
	got, err := a.AuditLog(context.Background(), "", time.Now().Add(-time.Hour), time.Now().Add(time.Hour), 100)
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(got)
	return got
}

func TestAuditOfWrites(t *testing.T) {
	a := auditTestApp(t, t.TempDir())
	for _, id := range []string{"boost_charge_voltage", "float_charge_voltage"} {
		if err := a.WriteRegister("inverter", id, 55.2); err != nil {
			t.Fatal(err)
		}
	}
	if err := (mqttCommands{a}).WriteRegister("inverter", "boost_charge_voltage", "55.6"); err != nil {
		t.Fatal(err)
	}
	if err := a.WriteRegister("inverter", "float_charge_voltage", 500); err == nil {
		t.Fatal("a voltage out of range was written")
	}

	got := changesOf(t, a)
	find := func(origin, item, result string) *history.Change {
		for i, c := range got {
			if c.Kind == history.ChangeWrite && c.Source == "inverter" && c.Origin == origin && c.Item == item && c.Result == result {
				return &got[i]
			}
		}
		t.Fatalf("no %s write of %s that is %s in %+v", origin, item, result, got)
		return nil
	}
	if c := find("panel", "float_charge_voltage", writeConfirmed); c.New != "55.2" || c.Device != "Inverter" || c.Unit != "V" || c.Name == "" || c.Detail != "" {
		t.Errorf("panel write %+v", c)
	}
	if c := find("mqtt", "boost_charge_voltage", writeConfirmed); c.Old != "55.2" || c.New != "55.6" {
		t.Errorf("mqtt write %+v", c)
	}
	if c := find("mqtt", "float_charge_voltage", writeFollowed); c.Old != "55.2" || c.New != "55.6" {
		t.Errorf("voltage changed along %+v", c)
	}
	if c := find("panel", "float_charge_voltage", writeNotSent); c.Old != "55.6" || c.New != "500" || c.Detail == "" {
		t.Errorf("refused write %+v", c)
	}
}

func TestAuditOfRefusalAndStormCharge(t *testing.T) {
	a := auditTestApp(t, t.TempDir())
	if err := (stormIO{a}).WriteRegister("mains_charge_current_limit", 80.0); err != nil {
		t.Fatal(err)
	}
	if err := (stormIO{a}).WriteHoldingWords(0xE026, []uint16{5}); err != nil {
		t.Fatal(err)
	}
	a.cfg.Mode = config.ModeInformation
	if err := a.WriteRegister("inverter", "mains_charge_current_limit", 20.0); !errors.Is(err, ErrInformationMode) {
		t.Fatalf("write in the information mode: %v", err)
	}
	got := changesOf(t, a)
	if len(got) != 3 {
		t.Fatalf("changes %+v", got)
	}
	if c := got[0]; c.Origin != "storm_charge" || c.Item != "mains_charge_current_limit" || c.Result != writeConfirmed {
		t.Errorf("session's write %+v", c)
	}
	if c := got[1]; c.Origin != "storm_charge" || c.Item != "0xE026" || c.New != "[5]" {
		t.Errorf("session's words %+v", c)
	}
	if c := got[2]; c.Origin != "panel" || c.Result != writeNotSent {
		t.Errorf("refused write %+v", c)
	}
}

func TestAuditOfClock(t *testing.T) {
	a := auditTestApp(t, t.TempDir())
	t.Setenv("TZ", "UTC")
	at := inverterclock.FromTime(time.Date(2020, 1, 2, 10, 0, 0, 0, time.UTC))
	if _, err := a.SetInverterClock("inverter", at); err != nil {
		t.Fatal(err)
	}
	// Years off: the sync refuses before it writes.
	if _, err := (mqttCommands{a}).SyncInverterClock("inverter"); err == nil {
		t.Fatal("a clock years off was synchronized")
	}
	got := changesOf(t, a)
	if len(got) != 2 {
		t.Fatalf("changes %+v", got)
	}
	if c := got[0]; c.Origin != "panel" || c.Item != "clock" || c.New != "2020-01-02 10:00:00" || c.Result != writeConfirmed {
		t.Errorf("set %+v", c)
	}
	if c := got[1]; c.Origin != "mqtt" || c.Old == "" || c.New != "" || c.Result != writeNotSent || c.Detail == "" {
		t.Errorf("sync %+v", c)
	}
}

func TestAuditOfSettings(t *testing.T) {
	a := auditTestApp(t, t.TempDir())
	cfg := a.GetConfig()
	cfg.MQTT.Password = "hush"
	cfg.StormCharge.TargetSOC = 90
	if err := a.UpdateConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if err := (mqttCommands{a}).UpdateChargePlans(func(s *config.StormChargeConfig) { s.Night.TargetSOC = 85 }); err != nil {
		t.Fatal(err)
	}
	got := changesOf(t, a)
	if len(got) != 3 {
		t.Fatalf("changes %+v", got)
	}
	if c := got[0]; c.Kind != history.ChangeConfig || c.Source != history.System || c.Item != "mqtt.password" || c.Old+c.New != "" {
		t.Errorf("password %+v", c)
	}
	if c := got[1]; c.Origin != "panel" || c.Item != "storm_charge.target_soc" || c.Old != "95" || c.New != "90" {
		t.Errorf("panel's setting %+v", c)
	}
	if c := got[2]; c.Origin != "mqtt" || c.Item != "storm_charge.night.target_soc" || c.New != "85" {
		t.Errorf("mqtt's setting %+v", c)
	}
}
