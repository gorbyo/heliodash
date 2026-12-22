// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package outages

import (
	"testing"
	"time"
)

func TestParseNotice(t *testing.T) {
	kyiv := time.FixedZone("EET", 2*3600)
	now := time.Date(2026, 12, 22, 18, 0, 0, 0, kyiv)
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, kyiv) }
	notice := "За вашою адресою в даний момент відсутня електроенергія\r\nПричина: Аварійні ремонтні роботи\r\n" +
		"Час початку – 14:11 22.12.2026\r\nОрієнтовний час відновлення електроенергії – до 20:30 22.12.2026\r\n\r\n" +
		"Дата оновлення інформації – 17:46 22.12.2026"
	for _, tt := range []struct {
		text   string
		until  time.Time
		reason string
	}{
		{notice, at(22, 20, 30), "Аварійні ремонтні роботи"},
		{" 20:30 ", at(22, 20, 30), ""},
		{"8:15", at(23, 8, 15), ""},
		{"08:15 24.12.2026", at(24, 8, 15), ""},
		{notice[:len(notice)-90], time.Time{}, ""},
		{"Час початку – 14:11 22.12.2026", time.Time{}, ""},
		{"17:00 22.12.2026", time.Time{}, ""},
		{"25:99", time.Time{}, ""},
		{"20:30 22.12.2027", time.Time{}, ""},
		{"", time.Time{}, ""},
	} {
		got, err := ParseNotice(tt.text, now, kyiv)
		if (err != nil) != tt.until.IsZero() || !got.Until.Equal(tt.until) || got.Reason != tt.reason {
			t.Errorf("%q: %+v, %v", tt.text, got, err)
		}
	}
}
