// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package diagnostics

import (
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/gorbyo/heliodash/internal/config"
)

// hidden stands for what a report leaves out.
const hidden = "<hidden>"

// minHidden is the shortest value of the configuration that is looked for in
// free text: a shorter one would be found in ordinary words.
const minHidden = 4

// patterns find addresses in free text whatever the configuration says. The
// scheme of a URL stays, as it tells how a device is connected.
var patterns = []struct {
	find    *regexp.Regexp
	replace string
}{
	{regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://)[^\s"',;)\]}]+`), "${1}" + hidden},
	{regexp.MustCompile(`(?i)[0-9a-f]{2}(?:[:_-][0-9a-f]{2}){5}`), hidden},
	{regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?\b`), hidden},
	{regexp.MustCompile(`(?i)\[[0-9a-f:]*:[0-9a-f:.]*(?:%\w+)?\](?::\d+)?`), hidden},
	{regexp.MustCompile(`(?i)\b(?:[0-9a-f]{1,4}:){3,7}[0-9a-f]{1,4}\b`), hidden},
	{regexp.MustCompile(`(?i)\b(?:[0-9a-f]{1,4}:){1,6}:[0-9a-f:]*`), hidden},
	// An adapter's path by its ID holds its serial number, and a home folder
	// its owner's name.
	{regexp.MustCompile(`(/dev/serial/by-id/)[^\s"',;)]+`), "${1}" + hidden},
	{regexp.MustCompile(`(/home/|/Users/)[^/\s"']+`), "${1}" + hidden},
	{regexp.MustCompile(`\blookup [^\s:]+`), "lookup " + hidden},
	{regexp.MustCompile(`[\w.+-]+@[\w-]+\.[\w.-]+`), hidden},
}

// scrubber takes out of free text, such as errors and log lines, what the
// configuration holds of secrets, addresses and names, and anything that
// looks like an address.
type scrubber struct{ values *strings.Replacer }

func newScrubber(cfg config.Config) scrubber {
	replace := map[string]string{}
	hide := func(value, with string) {
		if value = strings.TrimSpace(value); len(value) >= minHidden {
			replace[value] = with
		}
	}
	for _, bus := range cfg.Buses {
		if u, err := url.Parse(bus.Port); err == nil && u.Host != "" {
			hide(u.Host, hidden)
			hideHost(hide, u.Hostname())
		}
		hide(bus.APIKey, hidden)
		hide(bus.BLEAddress, hidden)
		hide(strings.ToLower(bus.BLEAddress), hidden)
		if bus.LoggerSerial != 0 {
			hide(strconv.FormatUint(uint64(bus.LoggerSerial), 10), hidden)
		}
	}
	if u, err := url.Parse(cfg.MQTT.Broker); err == nil {
		hideHost(hide, u.Hostname())
	}
	hide(cfg.MQTT.Password, hidden)
	n := cfg.Notifications
	hide(n.Telegram.Token, hidden)
	hide(n.Webhook.Token, hidden)
	hide(n.Webhook.URL, hidden)
	for _, dev := range cfg.Devices {
		// A name may tell whose station it is; the ID says which device.
		if dev.Name != dev.ID {
			hide(dev.Name, dev.ID)
		}
	}

	// The longest first, so that a value within another does not split it.
	values := make([]string, 0, len(replace))
	for value := range replace {
		values = append(values, value)
	}
	sort.Slice(values, func(i, j int) bool {
		if len(values[i]) != len(values[j]) {
			return len(values[i]) > len(values[j])
		}
		return values[i] < values[j]
	})
	pairs := make([]string, 0, 2*len(values))
	for _, value := range values {
		pairs = append(pairs, value, replace[value])
	}
	return scrubber{strings.NewReplacer(pairs...)}
}

// hideHost hides a host with a domain; a bare one, such as mqtt, is also a
// word, and the patterns find it where it is looked up.
func hideHost(hide func(value, with string), host string) {
	if strings.ContainsAny(host, ".:") {
		hide(host, hidden)
	}
}

func (s scrubber) clean(text string) string {
	text = s.values.Replace(text)
	for _, p := range patterns {
		text = p.find.ReplaceAllString(text, p.replace)
	}
	return text
}
