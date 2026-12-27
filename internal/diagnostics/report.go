// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package diagnostics makes a report on an installation for a bug report or
// a new device profile. The report is meant to be posted in public, so it
// is put together from the fields named here, not from the configuration
// with some left out: a new setting is not in it until someone adds it.
package diagnostics

import (
	"bytes"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/gorbyo/heliodash/internal/buildinfo"
	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/history"
	"github.com/gorbyo/heliodash/internal/linkquality"
	"github.com/gorbyo/heliodash/internal/registers"
	"github.com/gorbyo/heliodash/internal/state"
)

// Input is what a report is made from.
type Input struct {
	Now       time.Time
	StartedAt time.Time
	Build     buildinfo.Info
	// Install is how HelioDash runs, such as container.
	Install  string
	Config   config.Config
	Services map[string]state.ServiceStatus
	Devices  []Device
	// Events are the devices' latest faults and silences.
	Events []history.Event
	Log    []string
}

// Device is a configured device with its profile and latest values.
type Device struct {
	Config   config.DeviceConfig
	Kind     string
	Features []string
	Catalog  []registers.Register
	Snapshot state.Snapshot
	// ProfileYAML is the text of a profile of the user's own, empty for a
	// built-in one.
	ProfileYAML string
	// Link are the counts of its requests in the last day.
	Link []linkquality.Hour
}

type report struct {
	Generated string            `yaml:"generated"`
	HelioDash about             `yaml:"heliodash"`
	Settings  settings          `yaml:"settings"`
	Services  map[string]status `yaml:"services"`
	Buses     []bus             `yaml:"buses"`
	Devices   []device          `yaml:"devices"`
	Events    []string          `yaml:"device_events,omitempty"`
	Log       []string          `yaml:"log,omitempty"`
	Profiles  map[string]string `yaml:"own_profiles,omitempty"`
}

type about struct {
	Version  string `yaml:"version"`
	Commit   string `yaml:"commit"`
	Built    string `yaml:"built"`
	Go       string `yaml:"go"`
	Platform string `yaml:"platform"`
	Install  string `yaml:"install"`
	Uptime   string `yaml:"uptime"`
}

type settings struct {
	Mode         string `yaml:"mode"`
	FastInterval string `yaml:"fast_interval"`
	SlowInterval string `yaml:"slow_interval"`
	BatteryMode  string `yaml:"battery_mode"`
	History      bool   `yaml:"history"`
	ClockSync    bool   `yaml:"clock_sync"`
	NightCharge  bool   `yaml:"night_charge"`
	OutageCharge bool   `yaml:"charge_before_outage"`
}

type status struct {
	Status      string `yaml:"status"`
	LastSuccess string `yaml:"last_success,omitempty"`
	LastError   string `yaml:"last_error,omitempty"`
}

type bus struct {
	ID       string `yaml:"id"`
	Protocol string `yaml:"protocol"`
	Link     string `yaml:"link"`
	Serial   string `yaml:"serial,omitempty"`
	Timeout  string `yaml:"timeout"`
	// The characteristics of a Bluetooth device, when set.
	NotifyUUID string `yaml:"ble_notify_uuid,omitempty"`
	WriteUUID  string `yaml:"ble_write_uuid,omitempty"`
}

type device struct {
	ID         string   `yaml:"id"`
	Bus        string   `yaml:"bus"`
	SlaveID    uint8    `yaml:"slave_id"`
	Profile    string   `yaml:"profile"`
	OwnProfile bool     `yaml:"own_profile,omitempty"`
	PartOf     string   `yaml:"part_of,omitempty"`
	Kind       string   `yaml:"kind"`
	Features   []string `yaml:"features,omitempty,flow"`
	Status     status   `yaml:"status"`
	// Link are the last day's requests, in all and by the hour.
	Link []string `yaml:"link_24h,omitempty"`
	// Points are the values read, a line each, and Unread the IDs of the
	// points without one.
	Points []string `yaml:"points"`
	Unread []string `yaml:"unread,omitempty,flow"`
}

const intro = `# HelioDash diagnostics, for a bug report or a new device profile.
# Left out: passwords, keys, addresses, device names, the site, the outage
# queue, MQTT topics and serial numbers. Read it through before you post it.
`

// Report returns the report as YAML.
func Report(in Input) ([]byte, error) {
	scrub := newScrubber(in.Config)
	r := report{
		Generated: in.Now.Local().Format("2006-01-02 15:04:05 -07:00"),
		HelioDash: about{
			Version: in.Build.Version, Commit: in.Build.Commit, Built: in.Build.BuildDate,
			Go: runtime.Version(), Platform: runtime.GOOS + "/" + runtime.GOARCH,
			Install: in.Install, Uptime: in.Now.Sub(in.StartedAt).Round(time.Second).String(),
		},
		Settings: settingsOf(in.Config),
		Services: map[string]status{},
		Profiles: map[string]string{},
	}
	for name, s := range in.Services {
		r.Services[name] = statusOf(s, scrub)
	}
	for _, b := range in.Config.Buses {
		r.Buses = append(r.Buses, busOf(b))
	}
	for _, d := range in.Devices {
		r.Devices = append(r.Devices, deviceOf(d, scrub))
		if d.ProfileYAML != "" {
			r.Profiles[d.Config.Profile] = scrub.clean(d.ProfileYAML)
		}
	}
	for _, ev := range in.Events {
		r.Events = append(r.Events, eventLine(ev))
	}
	for _, line := range in.Log {
		r.Log = append(r.Log, scrub.clean(line))
	}

	var out bytes.Buffer
	out.WriteString(intro)
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(r); err != nil {
		return nil, err
	}
	return out.Bytes(), encoder.Close()
}

func settingsOf(cfg config.Config) settings {
	mode := config.ModeFull
	if !cfg.WritesAllowed() {
		mode = config.ModeInformation
	}
	return settings{
		Mode:         mode,
		FastInterval: cfg.Polling.FastInterval.Duration.String(),
		SlowInterval: cfg.Polling.SlowInterval.Duration.String(),
		BatteryMode:  cfg.System.BatteryModeOrDefault(),
		History:      !cfg.History.Disabled,
		ClockSync:    cfg.ClockSync.Auto,
		NightCharge:  cfg.StormCharge.Night.Enabled,
		OutageCharge: cfg.StormCharge.BeforeOutage.Enabled,
	}
}

func statusOf(s state.ServiceStatus, scrub scrubber) status {
	return status{Status: s.Status, LastSuccess: stamp(s.LastSuccess), LastError: scrub.clean(s.LastError)}
}

func busOf(b config.BusConfig) bus {
	out := bus{ID: b.ID, Protocol: b.NetworkProtocol, Timeout: b.Timeout.Duration.String(), NotifyUUID: b.BLENotifyUUID, WriteUUID: b.BLEWriteUUID}
	mode, err := b.ConnectionMode()
	if err == nil {
		out.Protocol = string(mode)
	}
	scheme, _, network := strings.Cut(b.Port, "://")
	switch {
	case network:
		out.Link = scheme
	case err == nil && mode.IsBluetooth():
		out.Link = "bluetooth"
	default:
		out.Link = "serial port"
		out.Serial = fmt.Sprintf("%d %d%s%d", b.BaudRate, b.DataBits, b.Parity, b.StopBits)
	}
	return out
}

func deviceOf(d Device, scrub scrubber) device {
	out := device{
		ID: d.Config.ID, Bus: d.Config.Bus, SlaveID: d.Config.SlaveID, Profile: d.Config.Profile,
		OwnProfile: d.ProfileYAML != "", PartOf: d.Config.PartOf, Kind: d.Kind, Features: d.Features,
		Status: statusOf(d.Snapshot.Services["modbus"], scrub),
		Link:   linkLines(d.Link),
	}
	for _, reg := range d.Catalog {
		if reg.Synthetic || reg.WriteOnly {
			continue
		}
		if value, ok := d.Snapshot.Value(reg.ID); ok {
			out.Points = append(out.Points, pointLine(reg, value))
		} else {
			out.Unread = append(out.Unread, reg.ID)
		}
	}
	return out
}

// pointLine shows a point as "0xE009 float_charge_voltage = 54.4 V [0088]
// 10:15:00", the raw words in hex.
func pointLine(reg registers.Register, value registers.DecodedValue) string {
	line := fmt.Sprintf("0x%04X ", reg.Address)
	if reg.ReadTable() != registers.TableHolding {
		line += string(reg.ReadTable()) + " "
	}
	line += reg.ID + " = "
	if private(reg) {
		return line + hidden
	}
	line += value.Rendered
	if reg.Unit != "" {
		line += " " + reg.Unit
	}
	words := make([]string, len(value.RawWords))
	for i, word := range value.RawWords {
		words[i] = fmt.Sprintf("%04X", word)
	}
	return fmt.Sprintf("%s [%s] %s", line, strings.Join(words, " "), value.UpdatedAt.Local().Format(time.TimeOnly))
}

// private reports whether a point may identify the device or its owner: a
// serial number, or text, which the device's maker or owner chose.
func private(reg registers.Register) bool {
	parts := strings.FieldsFunc(strings.ToLower(reg.ID), func(r rune) bool { return r == '_' || r == '-' })
	return reg.Type == registers.TypeString || slices.Contains(parts, "serial") || slices.Contains(parts, "sn")
}

func eventLine(ev history.Event) string {
	end := "now"
	if ev.End != nil {
		end = stamp(*ev.End)
	}
	line := fmt.Sprintf("%s %s %s - %s", ev.Kind, ev.Source, stamp(ev.Start), end)
	if ev.Kind == history.EventFault && ev.Detail != "" {
		line += " " + ev.Detail
	}
	return line
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format(time.DateTime)
}
