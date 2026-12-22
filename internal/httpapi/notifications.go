// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	"github.com/gorbyo/heliodash/internal/notify"
)

// NotificationProvider tells how the notifications do and tries them.
type NotificationProvider interface {
	NotificationStatus() []notify.Status
	TestNotification(ctx context.Context, cfg notify.Config) []notify.Result
}

// WithNotifications serves the notifications' status and test from p.
func (h *Handler) WithNotifications(p NotificationProvider) *Handler {
	h.notifications = p
	return h
}

// notificationRoutes are the owner's: guestPaths does not have them.
func (h *Handler) notificationRoutes(mux *http.ServeMux) {
	if h.notifications == nil {
		return
	}
	mux.HandleFunc("GET /api/v1/notifications", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"channels": h.notifications.NotificationStatus()})
	})
	mux.HandleFunc("POST /api/v1/notifications/test", h.handleTestNotification)
	mux.HandleFunc("POST /api/v1/notifications/telegram/chats", h.handleTelegramChats)
}

// notificationSettings reads the settings in the request, which need not be
// saved yet; a hidden secret in them is the stored one. It answers the
// request itself when they are wrong.
func (h *Handler) notificationSettings(w http.ResponseWriter, r *http.Request) (notify.Config, bool) {
	defer r.Body.Close()
	var cfg notify.Config
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&cfg); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return cfg, false
	}
	cfg, err := config.RestoreNotificationSecrets(cfg, h.store.GetConfig().Notifications)
	if err == nil {
		err = cfg.Validate()
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return cfg, false
	}
	return cfg, true
}

func (h *Handler) handleTestNotification(w http.ResponseWriter, r *http.Request) {
	cfg, ok := h.notificationSettings(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	results := h.notifications.TestNotification(ctx, cfg)
	if len(results) == 0 {
		writeError(w, http.StatusBadRequest, "set up Telegram or a webhook first")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": results})
}

func (h *Handler) handleTelegramChats(w http.ResponseWriter, r *http.Request) {
	cfg, ok := h.notificationSettings(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	chats, err := notify.TelegramChats(ctx, cfg.Telegram.Token)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"chats": chats})
}
