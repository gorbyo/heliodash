// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Package notify sends short messages about what happens at the
// installation, such as an outage, to a Telegram bot and to a webhook. A
// message that cannot be sent waits for the internet to come back, which
// often goes away together with the grid.
package notify

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// The kinds of messages, which a configuration can leave out.
const (
	KindOutage     = "outage"
	KindCharge     = "charge"
	KindFault      = "fault"
	KindOffline    = "offline"
	KindLowBattery = "low_battery"
)

// Kinds are all kinds of messages.
var Kinds = []string{KindOutage, KindCharge, KindFault, KindOffline, KindLowBattery}

// Languages are the languages the messages are written in.
var Languages = []string{"en", "uk"}

// The formats of a webhook.
const (
	// FormatJSON posts an object with title, message and priority, as
	// Gotify takes it, and the event.
	FormatJSON = "json"
	// FormatNtfy posts the text to a topic of ntfy.
	FormatNtfy = "ntfy"
)

// DefaultLowSOC is the state of charge of a low battery when none is set.
const DefaultLowSOC = 20

// Config sets where the messages go and which are left out. Its zero value
// sends none.
type Config struct {
	// Language is the messages' language, English when empty.
	Language string `yaml:"language,omitempty" json:"language,omitempty"`
	// Skip lists the kinds that are not sent.
	Skip []string `yaml:"skip,omitempty" json:"skip,omitempty"`
	// LowSOC is the state of charge, in percent, at which the battery is
	// low; zero means DefaultLowSOC.
	LowSOC   int      `yaml:"low_soc,omitempty" json:"lowSoc,omitempty"`
	Telegram Telegram `yaml:"telegram,omitempty" json:"telegram"`
	Webhook  Webhook  `yaml:"webhook,omitempty" json:"webhook"`
}

// Telegram is a bot and the chats it writes to.
type Telegram struct {
	Token string `yaml:"token,omitempty" json:"token,omitempty"`
	// ChatID is the only chat of a configuration from 0.15.0; the panel
	// saves Chats.
	ChatID string `yaml:"chat_id,omitempty" json:"chatId,omitempty"`
	Chats  []Chat `yaml:"chats,omitempty" json:"chats,omitempty"`
}

// Chat is a person, a group or a channel in Telegram. The name is only
// shown.
type Chat struct {
	ID   string `yaml:"id" json:"id"`
	Name string `yaml:"name,omitempty" json:"name,omitempty"`
}

// maxChats limits the chats of the bot: it is for a household.
const maxChats = 20

// Recipients returns every chat the bot writes to, each once.
func (t Telegram) Recipients() []Chat {
	var out []Chat
	for _, chat := range append([]Chat{{ID: t.ChatID}}, t.Chats...) {
		i := slices.IndexFunc(out, func(c Chat) bool { return c.ID == chat.ID })
		switch {
		case chat.ID == "":
		case i < 0:
			out = append(out, chat)
		case out[i].Name == "":
			out[i].Name = chat.Name
		}
	}
	return out
}

func (t Telegram) validate() error {
	if t.Token != "" && !telegramToken.MatchString(t.Token) {
		return errors.New("telegram: the token looks like 123456:ABC-DEF, as @BotFather gives it")
	}
	if len(t.Chats) > maxChats {
		return fmt.Errorf("telegram: no more than %d chats", maxChats)
	}
	if t.ChatID != "" && !telegramChat.MatchString(t.ChatID) {
		return errors.New("telegram: chat_id must be a number or an @channel")
	}
	for _, chat := range t.Chats {
		if !telegramChat.MatchString(chat.ID) {
			return errors.New("telegram: the id of a chat must be a number or an @channel")
		}
	}
	return nil
}

// Webhook is an address the messages are posted to.
type Webhook struct {
	URL    string `yaml:"url,omitempty" json:"url,omitempty"`
	Format string `yaml:"format,omitempty" json:"format,omitempty"`
	// Token is sent as a Bearer token, when set.
	Token string `yaml:"token,omitempty" json:"token,omitempty"`
}

// LowSOCOrDefault returns the state of charge of a low battery.
func (c Config) LowSOCOrDefault() int {
	if c.LowSOC == 0 {
		return DefaultLowSOC
	}
	return c.LowSOC
}

// Sends reports whether messages of a kind are sent.
func (c Config) Sends(kind string) bool { return !slices.Contains(c.Skip, kind) }

var (
	telegramToken = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)
	telegramChat  = regexp.MustCompile(`^(-?[0-9]+|@[A-Za-z0-9_]+)$`)
)

// Validate checks the settings.
func (c Config) Validate() error {
	if c.Language != "" && !slices.Contains(Languages, c.Language) {
		return fmt.Errorf("language must be one of %s, got %q", strings.Join(Languages, ", "), c.Language)
	}
	for _, kind := range c.Skip {
		if !slices.Contains(Kinds, kind) {
			return fmt.Errorf("skip: unknown event %q; known are %s", kind, strings.Join(Kinds, ", "))
		}
	}
	if c.LowSOC != 0 && (c.LowSOC < 5 || c.LowSOC > 95) {
		return errors.New("low_soc must be between 5 and 95")
	}
	if err := c.Telegram.validate(); err != nil {
		return err
	}
	if c.Webhook.URL != "" {
		u, err := url.Parse(c.Webhook.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("webhook: url must be an http or https address")
		}
	}
	switch c.Webhook.Format {
	case "", FormatJSON, FormatNtfy:
	default:
		return fmt.Errorf("webhook: format must be %s or %s, got %q", FormatJSON, FormatNtfy, c.Webhook.Format)
	}
	if strings.ContainsAny(c.Webhook.Token, "\r\n") {
		return errors.New("webhook: the token must be one line")
	}
	return nil
}
