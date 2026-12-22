// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Priority is how much a message should disturb.
type Priority string

const (
	// Quiet comes without a sound, as for a charge that went as planned.
	Quiet  Priority = "quiet"
	Normal Priority = "normal"
	Urgent Priority = "urgent"
)

// Message is one notification.
type Message struct {
	// Event names what happened, such as outage_started.
	Event    string    `json:"event"`
	Title    string    `json:"title"`
	Text     string    `json:"message"`
	Priority Priority  `json:"priority"`
	Time     time.Time `json:"time"`
}

// channel is a place messages are sent to.
type channel interface {
	// key names the channel's queue, and name the service.
	key() string
	name() string
	// recipient tells apart the channels of one service, empty when it has
	// only one.
	recipient() string
	send(ctx context.Context, client *http.Client, msg Message) error
}

// The names of the channels.
const (
	ChannelTelegram = "telegram"
	ChannelWebhook  = "webhook"
)

// channels returns the channels the configuration sets.
func (c Config) channels() []channel {
	var out []channel
	if c.Telegram.Token != "" {
		for _, chat := range c.Telegram.Recipients() {
			out = append(out, telegramChannel{token: c.Telegram.Token, chat: chat, api: telegramAPI})
		}
	}
	if c.Webhook.URL != "" {
		out = append(out, webhookChannel{c.Webhook})
	}
	return out
}

// refusedError is an answer that a repeat would not change, such as to a
// wrong token.
type refusedError struct{ error }

func (e refusedError) Unwrap() error { return e.error }

// post sends a request and returns the start of the answer. Its errors name
// no address: that of a bot, and often of a webhook, holds a secret.
func post(ctx context.Context, client *http.Client, address, contentType string, header map[string]string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return 0, nil, errors.New("the address cannot be used")
	}
	req.Header.Set("Content-Type", contentType)
	for key, value := range header {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return 0, nil, err
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, answer, err
}

// statusError turns an answer's status into an error, nil for a success.
func statusError(status int, detail string) error {
	if status >= 200 && status < 300 {
		return nil
	}
	err := fmt.Errorf("answered %d", status)
	if detail != "" {
		err = fmt.Errorf("answered %d: %s", status, detail)
	}
	// Asking for less haste, or a fault of the server, passes.
	if status >= 400 && status < 500 && status != http.StatusTooManyRequests && status != http.StatusRequestTimeout {
		return refusedError{err}
	}
	return err
}

// telegramAPI is the Telegram Bot API, https://core.telegram.org/bots/api.
const telegramAPI = "https://api.telegram.org"

// telegramChannel is one chat of the bot. Each has a queue of its own, so
// that one who blocked the bot does not hold up the rest.
type telegramChannel struct {
	token string
	chat  Chat
	api   string
}

func (telegramChannel) name() string { return ChannelTelegram }

func (t telegramChannel) key() string { return ChannelTelegram + ":" + t.chat.ID }

func (t telegramChannel) recipient() string {
	if t.chat.Name != "" {
		return t.chat.Name
	}
	return t.chat.ID
}

func (t telegramChannel) send(ctx context.Context, client *http.Client, msg Message) error {
	return t.call(ctx, client, "sendMessage", map[string]any{
		"chat_id":              t.chat.ID,
		"text":                 strings.TrimSpace(msg.Title + "\n" + msg.Text),
		"disable_notification": msg.Priority == Quiet,
	}, nil)
}

// call runs a method of the Bot API and decodes its result into out.
func (t telegramChannel) call(ctx context.Context, client *http.Client, method string, params map[string]any, out any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	status, answer, err := post(ctx, client, t.api+"/bot"+t.token+"/"+method, "application/json", nil, body)
	if err != nil {
		return err
	}
	var result struct {
		Description string          `json:"description"`
		Result      json.RawMessage `json:"result"`
	}
	decodeErr := json.Unmarshal(answer, &result)
	if status == http.StatusUnauthorized || status == http.StatusNotFound {
		return refusedError{errors.New("the bot token is wrong")}
	}
	if err := statusError(status, result.Description); err != nil {
		return err
	}
	if decodeErr != nil {
		return errors.New("the answer is not Telegram's")
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(result.Result, out)
}

// TelegramChats returns the chats that wrote to the bot of late, so that
// the owner need not find out a chat's number.
func TelegramChats(ctx context.Context, token string) ([]Chat, error) {
	if !telegramToken.MatchString(token) {
		return nil, errors.New("the token looks like 123456:ABC-DEF, as @BotFather gives it")
	}
	return telegramChannel{token: token, api: telegramAPI}.chats(ctx, newClient())
}

func (t telegramChannel) chats(ctx context.Context, client *http.Client) ([]Chat, error) {
	type inChat struct {
		Chat struct {
			ID        int64  `json:"id"`
			Title     string `json:"title"`
			FirstName string `json:"first_name"`
			LastName  string `json:"last_name"`
			Username  string `json:"username"`
		} `json:"chat"`
	}
	var updates []struct {
		Message     *inChat `json:"message"`
		ChannelPost *inChat `json:"channel_post"`
		Member      *inChat `json:"my_chat_member"`
	}
	if err := t.call(ctx, client, "getUpdates", map[string]any{"timeout": 0}, &updates); err != nil {
		return nil, err
	}
	chats, seen := []Chat{}, map[int64]bool{}
	for i := len(updates) - 1; i >= 0; i-- {
		for _, in := range []*inChat{updates[i].Message, updates[i].ChannelPost, updates[i].Member} {
			if in == nil || seen[in.Chat.ID] {
				continue
			}
			seen[in.Chat.ID] = true
			name := in.Chat.Title
			if name == "" {
				name = strings.TrimSpace(in.Chat.FirstName + " " + in.Chat.LastName)
			}
			if name == "" {
				name = in.Chat.Username
			}
			chats = append(chats, Chat{ID: fmt.Sprint(in.Chat.ID), Name: name})
		}
	}
	return chats, nil
}

type webhookChannel struct{ Webhook }

func (webhookChannel) name() string { return ChannelWebhook }

func (webhookChannel) key() string { return ChannelWebhook }

func (webhookChannel) recipient() string { return "" }

func (w webhookChannel) send(ctx context.Context, client *http.Client, msg Message) error {
	header := map[string]string{}
	if w.Token != "" {
		header["Authorization"] = "Bearer " + w.Token
	}
	contentType, body := "application/json", []byte(nil)
	if w.Format == FormatNtfy {
		// https://docs.ntfy.sh/publish/: priorities from 1 to 5, and a
		// title beyond ASCII as RFC 2047 encodes it.
		contentType, body = "text/plain; charset=utf-8", []byte(msg.Text)
		header["Title"] = mime.BEncoding.Encode("utf-8", msg.Title)
		header["Priority"] = map[Priority]string{Quiet: "2", Urgent: "4"}[msg.Priority]
		if header["Priority"] == "" {
			header["Priority"] = "3"
		}
	} else {
		// title, message and priority, from 0 to 10, are what Gotify takes.
		priority, ok := map[Priority]int{Quiet: 2, Urgent: 8}[msg.Priority]
		if !ok {
			priority = 5
		}
		var err error
		if body, err = json.Marshal(map[string]any{
			"event": msg.Event, "title": msg.Title, "message": msg.Text,
			"priority": priority, "time": msg.Time.Format(time.RFC3339),
		}); err != nil {
			return err
		}
	}
	status, _, err := post(ctx, client, w.URL, contentType, header, body)
	if err != nil {
		return err
	}
	return statusError(status, "")
}

func newClient() *http.Client { return &http.Client{Timeout: 20 * time.Second} }

// Result is how a test message went on one channel.
type Result struct {
	Channel string `json:"channel"`
	// Recipient is the chat's name or ID, for Telegram.
	Recipient string `json:"recipient,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Test sends msg to every channel of cfg at once, without a queue.
func Test(ctx context.Context, cfg Config, msg Message) []Result {
	channels, client := cfg.channels(), newClient()
	results := make([]Result, len(channels))
	var wg sync.WaitGroup
	for i, ch := range channels {
		results[i] = Result{Channel: ch.name(), Recipient: ch.recipient()}
		wg.Go(func() {
			if err := ch.send(ctx, client, msg); err != nil {
				results[i].Error = err.Error()
			}
		})
	}
	wg.Wait()
	return results
}
