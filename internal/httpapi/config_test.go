// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorbyo/heliodash/internal/config"
)

type fakeStore struct {
	cfg   config.Config
	saved *config.Config
}

func (f *fakeStore) GetConfig() config.Config { return f.cfg }

func (f *fakeStore) UpdateConfig(cfg config.Config) error {
	f.saved = &cfg
	f.cfg = cfg
	return nil
}

func storeWithSecrets() *fakeStore {
	cfg := config.Default()
	cfg.MQTT.Password = "mqtt-secret"
	cfg.Buses = append(cfg.Buses, config.BusConfig{ID: "ble", SerialConfig: config.SerialConfig{
		Port: "esphome://10.0.0.14:6053", NetworkProtocol: "esphome_ble",
		APIKey: "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=", BLEAddress: "AA:BB:CC:DD:EE:FF",
	}})
	return &fakeStore{cfg: cfg}
}

func TestGetConfigHidesSecrets(t *testing.T) {
	store := storeWithSecrets()
	rec := serve(t, &Handler{store: store}, "/api/v1/config")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	if strings.Contains(body, "mqtt-secret") || strings.Contains(body, store.cfg.Buses[1].APIKey) {
		t.Fatalf("secret in response: %s", body)
	}
	if !strings.Contains(body, config.SecretPlaceholder) {
		t.Fatalf("no placeholder in response: %s", body)
	}
}

func TestPutConfigKeepsHiddenSecrets(t *testing.T) {
	store := storeWithSecrets()
	h := &Handler{store: store}
	secret := store.cfg.Buses[1].APIKey

	// The panel sends back what it was given, with one change.
	var cfg config.Config
	if err := json.Unmarshal(serve(t, h, "/api/v1/config").Body.Bytes(), &cfg); err != nil {
		t.Fatal(err)
	}
	cfg.MQTT.ClientID = "changed"
	payload, _ := json.Marshal(cfg)

	rec := httptest.NewRecorder()
	h.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewReader(payload)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if store.saved == nil || store.saved.MQTT.ClientID != "changed" {
		t.Fatalf("not saved: %+v", store.saved)
	}
	if store.saved.MQTT.Password != "mqtt-secret" || store.saved.Buses[1].APIKey != secret {
		t.Fatalf("secrets lost: %q, %q", store.saved.MQTT.Password, store.saved.Buses[1].APIKey)
	}
}

func TestCrossOriginWritesAreRejected(t *testing.T) {
	store := storeWithSecrets()
	h := &Handler{store: store}
	payload, _ := json.Marshal(store.cfg.Redacted())

	cases := []struct {
		name    string
		headers map[string]string
		want    int
	}{
		{"other site", map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}, http.StatusForbidden},
		{"old browser, other origin", map[string]string{"Origin": "https://evil.example"}, http.StatusForbidden},
		{"the panel itself", map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "http://example.com"}, http.StatusOK},
		{"curl or a script", nil, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store.saved = nil
			req := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewReader(payload))
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			h.Routes().ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.want, rec.Body)
			}
			if (store.saved != nil) != (tc.want == http.StatusOK) {
				t.Fatalf("saved = %v with status %d", store.saved != nil, rec.Code)
			}
		})
	}

	// Reads stay open to other origins.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/config", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	h.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status %d", rec.Code)
	}
}

func TestProfilesListsBuiltInProfiles(t *testing.T) {
	rec := serve(t, &Handler{store: storeWithSecrets()}, "/api/v1/profiles")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var body struct {
		Profiles []struct{ Name, Manufacturer, Model, Kind string }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for _, p := range body.Profiles {
		found[p.Name] = p.Manufacturer + " " + p.Model + " " + p.Kind
	}
	if found["srne/asp_sh3"] != "SRNE ASP SH3 inverter" || found["rfn/bms"] == "" {
		t.Fatalf("profiles = %v", found)
	}
	if _, ok := found["srne/base"]; ok {
		t.Fatal("the abstract srne/base is offered")
	}
}
