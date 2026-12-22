// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package notify

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type request struct {
	path   string
	header http.Header
	body   string
}

// server records the requests and answers with what status and body say.
func server(t *testing.T, status *int, answer string) (*httptest.Server, *[]request) {
	t.Helper()
	var got []request
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, request{r.URL.Path, r.Header, string(body)})
		w.WriteHeader(*status)
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(s.Close)
	return s, &got
}

var outage = Message{Event: "outage_started", Title: "Світло зникло", Text: "З 21:02.", Priority: Urgent}

func TestTelegramSends(t *testing.T) {
	status := 200
	s, got := server(t, &status, `{"ok":true,"result":{}}`)
	ch := telegramChannel{Telegram{Token: "1:AbC", ChatID: "-42"}, s.URL}
	if err := ch.send(context.Background(), s.Client(), outage); err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte((*got)[0].body), &body); err != nil {
		t.Fatal(err)
	}
	if (*got)[0].path != "/bot1:AbC/sendMessage" || body["chat_id"] != "-42" || body["text"] != "Світло зникло\nЗ 21:02." || body["disable_notification"] != false {
		t.Errorf("request %+v", (*got)[0])
	}
}

func TestTelegramErrorsTellTheReasonAndNoToken(t *testing.T) {
	status := 401
	s, _ := server(t, &status, `{"ok":false,"description":"Unauthorized"}`)
	ch := telegramChannel{Telegram{Token: "1:SECRET", ChatID: "42"}, s.URL}
	err := ch.send(context.Background(), s.Client(), outage)
	if err == nil || !strings.Contains(err.Error(), "token is wrong") {
		t.Errorf("error %v", err)
	}
	s.Close()
	err = ch.send(context.Background(), http.DefaultClient, outage)
	if err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("error %v", err)
	}
}

func TestTelegramChats(t *testing.T) {
	status := 200
	s, _ := server(t, &status, `{"ok":true,"result":[
		{"message":{"chat":{"id":7,"first_name":"Test","last_name":"User"}}},
		{"my_chat_member":{"chat":{"id":-100,"title":"Home"}}},
		{"message":{"chat":{"id":7,"first_name":"Test","last_name":"User"}}}]}`)
	chats, err := telegramChannel{Telegram{Token: "1:A"}, s.URL}.chats(context.Background(), s.Client())
	if err != nil || len(chats) != 2 || chats[0] != (Chat{"7", "Test User"}) || chats[1] != (Chat{"-100", "Home"}) {
		t.Errorf("chats %v, %v", chats, err)
	}
}

func TestWebhookFormats(t *testing.T) {
	status := 200
	s, got := server(t, &status, "")
	for _, format := range []string{FormatNtfy, FormatJSON} {
		if err := (webhookChannel{Webhook{URL: s.URL + "/topic", Format: format, Token: "tk"}}).send(context.Background(), s.Client(), outage); err != nil {
			t.Fatal(err)
		}
	}
	ntfy, plain := (*got)[0], (*got)[1]
	title, err := new(mime.WordDecoder).DecodeHeader(ntfy.header.Get("Title"))
	if err != nil || title != outage.Title || ntfy.body != outage.Text || ntfy.header.Get("Priority") != "4" || ntfy.header.Get("Authorization") != "Bearer tk" {
		t.Errorf("ntfy request %+v", ntfy)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(plain.body), &body); err != nil {
		t.Fatal(err)
	}
	if body["title"] != outage.Title || body["message"] != outage.Text || body["priority"] != 8.0 || body["event"] != "outage_started" {
		t.Errorf("json request %+v", body)
	}
}

func TestQueueWaitsForTheInternetAcrossARestart(t *testing.T) {
	status := 503
	s, got := server(t, &status, "")
	path := filepath.Join(t.TempDir(), "queue.json")
	config := func() Config { return Config{Webhook: Webhook{URL: s.URL}} }
	now := time.Now()

	n := Open(path, config)
	for _, text := range []string{"one", "two"} {
		msg := outage
		msg.Text, msg.Time = text, now
		n.Send(msg)
	}
	n.deliver(context.Background(), now)
	n.deliver(context.Background(), now.Add(time.Second))
	if len(*got) != 1 {
		t.Fatalf("%d tries before the pause was over, want 1", len(*got))
	}
	if st := n.Status(); st[0].Pending != 2 || st[0].Error == "" {
		t.Errorf("status %+v", st)
	}

	status = 200
	n = Open(path, config)
	n.deliver(context.Background(), now.Add(time.Minute))
	if len(*got) != 3 || !strings.Contains((*got)[1].body, "one") || !strings.Contains((*got)[2].body, "two") {
		t.Fatalf("requests %+v", *got)
	}
	if st := n.Status(); st[0].Pending != 0 || st[0].Error != "" || st[0].LastSent == nil {
		t.Errorf("status %+v", st)
	}
}

func TestQueueDropsWhatIsRefusedOrOld(t *testing.T) {
	status := 403
	s, got := server(t, &status, "")
	config := Config{Webhook: Webhook{URL: s.URL}}
	n := Open(filepath.Join(t.TempDir(), "queue.json"), func() Config { return config })
	now := time.Now()
	msg := outage
	msg.Time = now
	n.Send(msg)
	n.deliver(context.Background(), now)
	n.deliver(context.Background(), now.Add(time.Hour))
	if len(*got) != 1 || n.Status()[0].Pending != 0 || n.Status()[0].Error == "" {
		t.Errorf("%d tries, status %+v", len(*got), n.Status())
	}
	msg.Time = now.Add(-maxAge - time.Minute)
	n.Send(msg)
	n.deliver(context.Background(), now)
	if len(*got) != 1 || n.Status()[0].Pending != 0 {
		t.Errorf("an old message was sent or kept")
	}
	msg.Time = now
	n.Send(msg)
	config = Config{}
	n.deliver(context.Background(), now)
	if len(n.saved.Lanes) != 0 {
		t.Errorf("the queue of a channel taken away was kept")
	}
}

func TestConfigValidate(t *testing.T) {
	for name, cfg := range map[string]Config{
		"language": {Language: "xx"},
		"skip":     {Skip: []string{"nothing"}},
		"low soc":  {LowSOC: 99},
		"token":    {Telegram: Telegram{Token: "1/../x"}},
		"chat":     {Telegram: Telegram{ChatID: "me"}},
		"url":      {Webhook: Webhook{URL: "file:///etc/passwd"}},
		"format":   {Webhook: Webhook{Format: "xml"}},
	} {
		if cfg.Validate() == nil {
			t.Errorf("%s: no error", name)
		}
	}
	good := Config{Language: "uk", Skip: []string{KindCharge}, LowSOC: 30, Telegram: Telegram{"123:Ab_-", "-100123"}, Webhook: Webhook{"https://ntfy.example/t", FormatNtfy, ""}}
	if err := good.Validate(); err != nil {
		t.Error(err)
	}
}
