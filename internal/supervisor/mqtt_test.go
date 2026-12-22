// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package supervisor

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestMQTTReadsTheService(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/services/mqtt" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q", got)
		}
		w.Write([]byte(`{"result":"ok","data":{"addon":"core_mosquitto","host":"core-mosquitto","port":1883,"ssl":false,"protocol":"3.1.1","username":"addons","password":"pw"}}`))
	}))
	defer srv.Close()

	got, err := New(srv.URL, "secret").MQTT(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := MQTT{Broker: "tcp://core-mosquitto:1883", Username: "addons", Password: "pw"}
	if got != want {
		t.Fatalf("MQTT() = %+v, want %+v", got, want)
	}
}

func TestMQTTUsesSSL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"result":"ok","data":{"host":"broker","port":8883,"ssl":true}}`))
	}))
	defer srv.Close()

	got, err := New(srv.URL, "t").MQTT(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Broker != "ssl://broker:8883" {
		t.Fatalf("Broker = %q", got.Broker)
	}
}

func TestMQTTWithoutService(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"result":"error","message":"No mqtt service"}`))
	}))
	defer srv.Close()

	if _, err := New(srv.URL, "t").MQTT(context.Background()); !errors.Is(err, ErrNoService) {
		t.Fatalf("err = %v, want ErrNoService", err)
	}
}

func TestMQTTCacheAsksAgainAfterTTLOrForget(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Write([]byte(`{"result":"ok","data":{"host":"h","port":1883}}`))
	}))
	defer srv.Close()

	now := time.Unix(0, 0)
	cache := NewMQTTCache(New(srv.URL, "t"), time.Minute)
	cache.now = func() time.Time { return now }

	for range 3 {
		if _, err := cache.Get(); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
	now = now.Add(2 * time.Minute)
	cache.Get()
	cache.Forget()
	cache.Get()
	if calls.Load() != 3 {
		t.Fatalf("calls = %d, want 3", calls.Load())
	}
}

func TestFromEnv(t *testing.T) {
	t.Setenv("SUPERVISOR_TOKEN", "")
	if FromEnv() != nil {
		t.Fatal("FromEnv() without a token is not nil")
	}
	t.Setenv("SUPERVISOR_TOKEN", "x")
	if FromEnv() == nil {
		t.Fatal("FromEnv() with a token is nil")
	}
}
