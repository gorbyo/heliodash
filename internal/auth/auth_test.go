package auth

import (
	"errors"
	"os"
	"path/filepath"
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
	if got, ok := s.CheckSession(token, now.Add(time.Hour)); !ok || !got.Equal(expires) {
		t.Fatalf("fresh session rejected: %v %v", got, ok)
	}
	if _, ok := s.CheckSession(token, expires); ok {
		t.Fatal("expired session accepted")
	}
	for _, bad := range []string{"", "nodot", "1.abc", token + "x", "9999999999" + token[10:]} {
		if _, ok := s.CheckSession(bad, now); ok {
			t.Errorf("bad token %q accepted", bad)
		}
	}

	// The key is kept, so sessions survive a restart.
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reopened.CheckSession(token, now); !ok {
		t.Fatal("session lost on reopen")
	}

	// A new password ends every session.
	if err := reopened.SetPassword("brand new pass"); err != nil {
		t.Fatal(err)
	}
	if _, ok := reopened.CheckSession(token, now); ok {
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
