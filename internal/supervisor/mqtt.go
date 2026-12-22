// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

// Package supervisor talks to the Home Assistant Supervisor when HelioDash
// runs as a Home Assistant add-on.
package supervisor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultURL is where the Supervisor answers inside an add-on.
const DefaultURL = "http://supervisor"

// MQTT is a broker that the Supervisor offers, such as the Mosquitto add-on.
type MQTT struct {
	// Broker is a URL for the MQTT client, such as tcp://core-mosquitto:1883.
	Broker   string
	Username string
	Password string
}

// ErrNoService means that no add-on provides MQTT.
var ErrNoService = errors.New("no mqtt service in home assistant")

// Client asks the Supervisor for services.
type Client struct {
	url   string
	token string
	http  *http.Client
}

// FromEnv returns a client when SUPERVISOR_TOKEN is set, as it is in an
// add-on, and nil otherwise.
func FromEnv() *Client {
	token := strings.TrimSpace(os.Getenv("SUPERVISOR_TOKEN"))
	if token == "" {
		return nil
	}
	return New(DefaultURL, token)
}

// New returns a client for the Supervisor at url.
func New(url, token string) *Client {
	return &Client{
		url:   strings.TrimSuffix(url, "/"),
		token: token,
		http:  &http.Client{Timeout: 5 * time.Second},
	}
}

// MQTT returns the broker the Supervisor offers. It needs mqtt in the
// services of the add-on's config.
func (c *Client) MQTT(ctx context.Context) (MQTT, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url+"/services/mqtt", nil)
	if err != nil {
		return MQTT{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return MQTT{}, fmt.Errorf("supervisor: %w", err)
	}
	defer resp.Body.Close()

	var body struct {
		Result  string `json:"result"`
		Message string `json:"message"`
		Data    struct {
			Host     string `json:"host"`
			Port     int    `json:"port"`
			SSL      bool   `json:"ssl"`
			Username string `json:"username"`
			Password string `json:"password"`
		} `json:"data"`
	}
	// The Supervisor answers 400 with a message when no add-on provides
	// the service.
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return MQTT{}, fmt.Errorf("supervisor: %s: %w", resp.Status, err)
	}
	if resp.StatusCode != http.StatusOK || body.Result != "ok" {
		if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusNotFound {
			return MQTT{}, ErrNoService
		}
		return MQTT{}, fmt.Errorf("supervisor: %s: %s", resp.Status, body.Message)
	}
	if body.Data.Host == "" || body.Data.Port <= 0 {
		return MQTT{}, ErrNoService
	}
	scheme := "tcp"
	if body.Data.SSL {
		scheme = "ssl"
	}
	return MQTT{
		Broker:   scheme + "://" + net.JoinHostPort(body.Data.Host, strconv.Itoa(body.Data.Port)),
		Username: body.Data.Username,
		Password: body.Data.Password,
	}, nil
}

// MQTTCache keeps the Supervisor's broker for a while, so that asking for it
// on every sync costs nothing.
type MQTTCache struct {
	client *Client
	ttl    time.Duration
	now    func() time.Time

	mu      sync.Mutex
	value   MQTT
	err     error
	fetched time.Time
}

// NewMQTTCache returns a cache that asks client again after ttl.
func NewMQTTCache(client *Client, ttl time.Duration) *MQTTCache {
	return &MQTTCache{client: client, ttl: ttl, now: time.Now}
}

// Get returns the broker, asking the Supervisor when the last answer is older
// than the cache's ttl or was an error older than a tenth of it.
func (c *MQTTCache) Get() (MQTT, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	age := c.now().Sub(c.fetched)
	fresh := !c.fetched.IsZero() && age < c.ttl
	if c.err != nil {
		fresh = !c.fetched.IsZero() && age < c.ttl/10
	}
	if fresh {
		return c.value, c.err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c.value, c.err = c.client.MQTT(ctx)
	c.fetched = c.now()
	return c.value, c.err
}

// Forget drops the cached answer, so that the next Get asks again, such as
// after the broker refused the credentials.
func (c *MQTTCache) Forget() {
	c.mu.Lock()
	c.fetched = time.Time{}
	c.mu.Unlock()
}
