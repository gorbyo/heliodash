// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package auth

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func init() {
	hashIterations = 1000
}

func openTemp(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "auth.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return s, path
}

func TestOpenCreatesFileWithKey(t *testing.T) {
	s, path := openTemp(t)
	if s.HasPassword() {
		t.Fatal("new store has a password")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("auth file mode = %v, want 0600", mode)
	}
}

func TestPasswordRoundTripAndReopen(t *testing.T) {
	s, path := openTemp(t)
	if _, err := s.CheckPassword("whatever"); !errors.Is(err, ErrNoPassword) {
		t.Fatalf("check before set: err = %v", err)
	}
	if err := s.SetFirstPassword("short"); err == nil {
		t.Fatal("short password accepted")
	}
	if err := s.SetFirstPassword("correct horse"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFirstPassword("another one"); !errors.Is(err, ErrPasswordSet) {
		t.Fatalf("second first password: err = %v", err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		password string
		want     bool
	}{
		{"correct horse", true},
		{"correct horsE", false},
		{"", false},
	} {
		ok, err := reopened.CheckPassword(tc.password)
		if err != nil || ok != tc.want {
			t.Errorf("CheckPassword(%q) = %v, %v; want %v", tc.password, ok, err, tc.want)
		}
	}
}

func TestSessions(t *testing.T) {
	s, path := openTemp(t)
	now := time.Unix(1_800_000_000, 0)
	token, expires := s.NewSession(now)
	if want := now.Add(SessionLifetime); !expires.Equal(want) {
		t.Fatalf("expires = %v, want %v", expires, want)
	}
	if got, _, ok := s.CheckSession(token, now.Add(time.Hour)); !ok || !got.Equal(expires) {
		t.Fatalf("fresh session rejected: %v %v", got, ok)
	}
	if _, _, ok := s.CheckSession(token, expires); ok {
		t.Fatal("expired session accepted")
	}
	for _, bad := range []string{"", "nodot", "1.abc", token + "x", "9999999999" + token[10:]} {
		if _, _, ok := s.CheckSession(bad, now); ok {
			t.Errorf("bad token %q accepted", bad)
		}
	}

	// The key is kept, so sessions survive a restart.
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := reopened.CheckSession(token, now); !ok {
		t.Fatal("session lost on reopen")
	}

	// A new password ends every session.
	if err := reopened.SetPassword("brand new pass"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := reopened.CheckSession(token, now); ok {
		t.Fatal("session survived a password change")
	}
}

func TestLimiter(t *testing.T) {
	l := NewLimiter()
	now := time.Unix(1_800_000_000, 0)
	for range freeAttempts - 1 {
		l.Fail("a", now)
	}
	if w := l.Wait("a", now); w != 0 {
		t.Fatalf("locked out after %d failures: %v", freeAttempts-1, w)
	}
	l.Fail("a", now)
	if w := l.Wait("a", now); w != firstLockout {
		t.Fatalf("wait after %d failures = %v, want %v", freeAttempts, w, firstLockout)
	}
	if w := l.Wait("b", now); w != 0 {
		t.Fatalf("other client locked out: %v", w)
	}
	l.Fail("a", now)
	if w := l.Wait("a", now); w != 2*firstLockout {
		t.Fatalf("wait doubles: got %v", w)
	}
	for range 20 {
		l.Fail("a", now)
	}
	if w := l.Wait("a", now); w != maxLockout {
		t.Fatalf("wait capped: got %v", w)
	}
	if w := l.Wait("a", now.Add(maxLockout)); w != 0 {
		t.Fatalf("still locked after the lockout: %v", w)
	}
	l.Succeed("a")
	l.Fail("a", now)
	if w := l.Wait("a", now); w != 0 {
		t.Fatalf("success did not clear the count: %v", w)
	}
}

func TestGuestPassword(t *testing.T) {
	s, path := openTemp(t)
	if err := s.SetFirstPassword("owner-pass-1"); err != nil {
		t.Fatal(err)
	}
	if role, ok, err := s.CheckLogin("guest-pass-1"); err != nil || ok {
		t.Fatalf("guest login without a guest password = %v, %v, %v", role, ok, err)
	}
	if err := s.SetGuestPassword("owner-pass-1"); !errors.Is(err, ErrSameAsOwner) {
		t.Fatalf("the owner's password as the guest's: %v", err)
	}
	if err := s.SetGuestPassword("short"); err == nil {
		t.Fatal("a short guest password was accepted")
	}
	if err := s.SetGuestPassword("guest-pass-1"); err != nil {
		t.Fatal(err)
	}
	for password, want := range map[string]Role{"owner-pass-1": RoleOwner, "guest-pass-1": RoleGuest} {
		if role, ok, err := s.CheckLogin(password); err != nil || !ok || role != want {
			t.Fatalf("CheckLogin(%q) = %v, %v, %v; want %v", password, role, ok, err, want)
		}
	}
	if ok, _ := s.CheckPassword("guest-pass-1"); ok {
		t.Fatal("the guest password passes as the owner's")
	}

	now := time.Unix(1_800_000_000, 0)
	owner, _ := s.NewSession(now)
	guest, _ := s.NewSessionFor(RoleGuest, now)
	if _, role, ok := s.CheckSession(guest, now); !ok || role != RoleGuest {
		t.Fatalf("guest session = %v, %v", role, ok)
	}
	// A guest token without its prefix is not an owner's.
	if _, _, ok := s.CheckSession(strings.TrimPrefix(guest, guestTokenPrefix), now); ok {
		t.Fatal("a guest token passed as an owner's")
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, role, ok := reopened.CheckSession(guest, now); !ok || role != RoleGuest {
		t.Fatal("the guest session did not survive a restart")
	}

	// Changing the guest password ends the guests' sessions only.
	if err := s.SetGuestPassword("guest-pass-2"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := s.CheckSession(guest, now); ok {
		t.Fatal("a guest session outlived a new guest password")
	}
	if _, role, ok := s.CheckSession(owner, now); !ok || role != RoleOwner {
		t.Fatal("a new guest password ended the owner's session")
	}
	// A new owner password keeps the guest password.
	if err := s.SetPassword("owner-pass-2"); err != nil {
		t.Fatal(err)
	}
	if role, ok, _ := s.CheckLogin("guest-pass-2"); !ok || role != RoleGuest {
		t.Fatal("a new owner password removed the guest's")
	}
	guest, _ = s.NewSessionFor(RoleGuest, now)
	if err := s.SetGuestPassword(""); err != nil {
		t.Fatal(err)
	}
	if s.HasGuestPassword() {
		t.Fatal("the guest password was not removed")
	}
	if _, _, ok := s.CheckSession(guest, now); ok {
		t.Fatal("a guest session outlived the removed guest password")
	}
}
