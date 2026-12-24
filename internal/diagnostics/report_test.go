// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package diagnostics

import (
	"fmt"
	"log"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/notify"
	"github.com/gorbyo/heliodash/internal/outages"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
)

// privateConfig holds a value in every setting a report must not show, and
// returns those values.
func privateConfig() (config.Config, []string) {
	cfg := config.Default()
	cfg.Buses = []config.BusConfig{
		{ID: "main", SerialConfig: config.SerialConfig{Port: "tcp://gateway.kovalenko.example:8001", NetworkProtocol: "modbus_tcp", LoggerSerial: 2712345678}},
		{ID: "ble", SerialConfig: config.SerialConfig{Port: "esphome://10.11.12.13:6053", NetworkProtocol: "esphome_ble", APIKey: "a2V5a2V5a2V5", BLEAddress: "C8:47:80:11:22:33"}},
		{ID: "usb", SerialConfig: config.SerialConfig{Port: "/dev/serial/by-id/usb-FTDI_A50285BI-if00", NetworkProtocol: "rtu", BaudRate: 9600, DataBits: 8, Parity: "N", StopBits: 1}},
	}
	cfg.Devices = []config.DeviceConfig{{ID: "inverter", Name: "Kovalenko attic", Bus: "main", SlaveID: 1, Profile: "acme/one", TopicPrefix: "kovalenko-home/inv"}}
	cfg.MQTT.Broker, cfg.MQTT.Username, cfg.MQTT.Password = "tcp://broker.kovalenko.example:1883", "mqtt-kovalenko", "brokerpass"
	cfg.MQTT.TopicPrefix, cfg.MQTT.ClientID = "kovalenko-home", "kovalenko-client"
	cfg.HTTP.Listen = "192.168.77.5:8080"
	cfg.Site = config.SiteConfig{Country: "UA", Latitude: 50.123456, Longitude: 30.654321}
	cfg.Outages.Sources = []outages.SourceConfig{{Type: outages.TypeICal, URL: "https://calendar.example/private-abc", Group: "queue-6.1"}}
	cfg.Notifications = notify.Config{
		Telegram: notify.Telegram{Token: "123456:telegramtoken", ChatID: "987654321", Chats: []notify.Chat{{ID: "555666777", Name: "Olena"}}},
		Webhook:  notify.Webhook{URL: "https://ntfy.example/hushtopic", Token: "webhooktoken"},
	}
	cfg.History.Path = "/home/kovalenko/history.db"
	return cfg, []string{
		"ovalenko", "2712345678", "10.11.12.13", "a2V5", "C8:47:80", "c8:47:80", "C8_47_80", "A50285BI", "mqtt-", "brokerpass",
		"192.168", "50.12", "30.65", "calendar.example", "private-abc", "6.1", "telegramtoken", "987654321", "555666777", "Olena", "ntfy", "hushtopic", "webhooktoken",
		"fe80", "SN0012345", "dialup",
	}
}

func TestReportHoldsNothingPrivate(t *testing.T) {
	cfg, private := privateConfig()
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	errorText := `dial tcp 10.11.12.13:6053 for Kovalenko attic: lookup gateway.kovalenko.example on [fe80::1%eth0]:53: ` +
		`c8:47:80:11:22:33 at /org/bluez/hci0/dev_C8_47_80_11_22_33, logger 2712345678, https://ntfy.example/hushtopic`
	recent := &Log{}
	logger := log.New(recent, "", log.LstdFlags)
	logger.Printf("modbus open failed: %s", errorText)
	logger.Printf("device inverter (Kovalenko attic) profile acme/one on bus usb (/dev/serial/by-id/usb-FTDI_A50285BI-if00)")
	logger.Printf("history in /home/kovalenko/history.db")
	logger.Printf("configuration changed: mqtt.username: dialup")

	catalog := []registers.Register{
		{ID: "battery_voltage", Address: 0x0101, Count: 1, Unit: "V"},
		{ID: "grid_power", Address: 0x0200, Count: 1, Table: registers.TableInput},
		{ID: "serial_number", Address: 0x0035, Count: 2, Type: registers.TypeUint32},
		{ID: "owner_text", Address: 0x0040, Count: 4, Type: registers.TypeString},
		{ID: "never_read", Address: 0x0050, Count: 1},
	}
	values := []registers.DecodedValue{
		{ID: "battery_voltage", Rendered: "53.4", RawWords: []uint16{0x0216}, UpdatedAt: now},
		{ID: "grid_power", Rendered: "-5", RawWords: []uint16{0xFFFB}, UpdatedAt: now},
		{ID: "serial_number", Rendered: "SN0012345", RawWords: []uint16{0x534E, 0x3030}, UpdatedAt: now},
		{ID: "owner_text", Rendered: "Kovalenko", RawWords: []uint16{0x4B6F}, UpdatedAt: now},
	}
	end := now.Add(-time.Hour)
	out, err := Report(Input{
		Now: now, StartedAt: now.Add(-time.Minute), Install: "container", Config: cfg,
		Services: map[string]state.ServiceStatus{"mqtt": {Status: "error", LastError: errorText}},
		Devices: []Device{{Config: cfg.Devices[0], Kind: "inverter", Catalog: catalog, ProfileYAML: "# for Kovalenko attic\nschema: 2\n",
			Snapshot: state.Snapshot{Telemetry: values, Services: map[string]state.ServiceStatus{"modbus": {Status: "error", LastError: errorText}}}}},
		Events: []history.Event{{Kind: history.EventFault, Source: "inverter", Start: now.Add(-2 * time.Hour), End: &end,
			EventData: history.EventData{Name: "Kovalenko attic", Detail: "fault_code_1_19"}}},
		Log: recent.Lines(),
	})
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, value := range private {
		if strings.Contains(text, value) {
			t.Errorf("the report shows %q", value)
		}
	}
	for _, want := range []string{
		"0x0101 battery_voltage = 53.4 V [0216]", "0x0200 input grid_power = -5 [FFFB]", "0x0035 serial_number = " + hidden,
		"unread: [never_read]", "link: tcp", now.Local().Format("2006-01-02 15:04:05 -07:00"), "link: esphome", "9600 8N1", "install: container", "fault_code_1_19", "history in /home/", "schema: 2",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the report lacks %q", want)
		}
	}
	var back map[string]any
	if err := yaml.Unmarshal(out, &back); err != nil {
		t.Errorf("not YAML: %v", err)
	}
	if t.Failed() {
		t.Log(text)
	}
}

func TestLogKeepsTheLastLines(t *testing.T) {
	recent := &Log{}
	for i := range logLines + 5 {
		fmt.Fprintf(recent, "2026/12/24 10:00:00 modbus line %d\n", i)
	}
	fmt.Fprint(recent, "2026/12/24 10:00:00 configuration changed: site.latitude: 1 -> 2\nodd\n")
	lines := recent.Lines()
	if len(lines) != logLines || !strings.HasSuffix(lines[0], "line 5") || !strings.HasSuffix(lines[logLines-1], fmt.Sprintf("line %d", logLines+4)) {
		t.Fatalf("%d lines, from %q to %q", len(lines), lines[0], lines[len(lines)-1])
	}
	if got := (*Log)(nil).Lines(); got != nil {
		t.Errorf("lines of no log: %v", got)
	}
}

func TestScrubberLeavesOrdinaryText(t *testing.T) {
	s := newScrubber(config.Default())
	for _, text := range []string{
		"2026/12/24 10:15:00 modbus write confirmed by readback id=float_charge_voltage address=0xE009 rendered=54.4",
		"storm charge battery at 55.05 V, within 0.20 V of the 55.20 V charge voltage",
		"write 0xE205/1: modbus: timeout (sent twice)",
	} {
		if got := s.clean(text); got != text {
			t.Errorf("%q became %q", text, got)
		}
	}
}
