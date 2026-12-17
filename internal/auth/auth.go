// Package auth keeps the web panel password and signs its login sessions.
//
// The password is stored as a PBKDF2-SHA256 hash in auth.json next to the
// configuration file, with the key that signs the session cookies. A
// session is stateless: the cookie carries its expiry and an HMAC of it, so
// sessions survive a restart. Setting a new password replaces the key,
// which ends every session.
package auth

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// MinPasswordLength and MaxPasswordLength bound a password, in
	// characters.
	MinPasswordLength = 8
	MaxPasswordLength = 256

	// SessionLifetime is how long a login lasts.
	SessionLifetime = 30 * 24 * time.Hour

	hashScheme = "pbkdf2-sha256"
	saltBytes  = 16
	keyBytes   = 32
)

// hashIterations is the PBKDF2 work factor of new hashes, as OWASP
// recommends for SHA-256. Tests lower it.
var hashIterations = 600_000

var (
	// ErrPasswordSet is returned when a first password is set while one
	// already exists.
	ErrPasswordSet = errors.New("a password is already set")
	// ErrNoPassword is returned when a password is checked before one is set.
	ErrNoPassword = errors.New("no password is set")
)

// PathFor returns the auth file of a configuration file.
func PathFor(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "auth.json")
}

type fileData struct {
	PasswordHash string `json:"password_hash,omitempty"`
	SessionKey   []byte `json:"session_key"`
}

// Store holds the password hash and the session key, and writes them back
// to its file on each change.
type Store struct {
	path string

	mu   sync.RWMutex
	data fileData

	// check lets one password hash be computed at a time, so a flood of
	// logins cannot take every CPU.
	check sync.Mutex
}

// Open reads the auth file at path, creating it with a new session key if
// it does not exist.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	raw, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := json.Unmarshal(raw, &s.data); err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		if s.data.PasswordHash != "" {
			if _, _, _, err := parseHash(s.data.PasswordHash); err != nil {
				return nil, fmt.Errorf("read %s: %w", path, err)
			}
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		return nil, err
	}
	if len(s.data.SessionKey) < keyBytes {
		s.data.SessionKey = randomBytes(keyBytes)
		if err := s.save(s.data); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// HasPassword reports whether a password is set.
func (s *Store) HasPassword() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data.PasswordHash != ""
}

// ValidatePassword reports why a new password is not acceptable.
func ValidatePassword(password string) error {
	n := utf8.RuneCountInString(password)
	if n < MinPasswordLength {
		return fmt.Errorf("the password must be at least %d characters", MinPasswordLength)
	}
	if n > MaxPasswordLength {
		return fmt.Errorf("the password must be at most %d characters", MaxPasswordLength)
	}
	return nil
}

// SetFirstPassword sets the password when none is set yet.
func (s *Store) SetFirstPassword(password string) error {
	return s.setPassword(password, true)
}

// SetPassword replaces the password and ends every session.
func (s *Store) SetPassword(password string) error {
	return s.setPassword(password, false)
}

func (s *Store) setPassword(password string, first bool) error {
	if err := ValidatePassword(password); err != nil {
		return err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if first && s.data.PasswordHash != "" {
		return ErrPasswordSet
	}
	next := fileData{PasswordHash: hash, SessionKey: randomBytes(keyBytes)}
	if err := s.save(next); err != nil {
		return err
	}
	s.data = next
	return nil
}

// CheckPassword reports whether password is the one set.
func (s *Store) CheckPassword(password string) (bool, error) {
	s.mu.RLock()
	stored := s.data.PasswordHash
	s.mu.RUnlock()
	if stored == "" {
		return false, ErrNoPassword
	}
	iterations, salt, want, err := parseHash(stored)
	if err != nil {
		return false, err
	}
	if utf8.RuneCountInString(password) > MaxPasswordLength {
		return false, nil
	}
	s.check.Lock()
	got, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(want))
	s.check.Unlock()
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// NewSession returns a session token that is valid until the returned
// time.
func (s *Store) NewSession(now time.Time) (string, time.Time) {
	expires := now.Add(SessionLifetime).Truncate(time.Second)
	exp := strconv.FormatInt(expires.Unix(), 10)
	return exp + "." + s.sign(exp), expires
}

// CheckSession reports whether token is a valid session at now, and when
// it expires.
func (s *Store) CheckSession(token string, now time.Time) (time.Time, bool) {
	exp, mac, ok := strings.Cut(token, ".")
	if !ok {
		return time.Time{}, false
	}
	if !hmac.Equal([]byte(mac), []byte(s.sign(exp))) {
		return time.Time{}, false
	}
	unix, err := strconv.ParseInt(exp, 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	expires := time.Unix(unix, 0)
	if !now.Before(expires) {
		return time.Time{}, false
	}
	return expires, true
}

func (s *Store) sign(exp string) string {
	s.mu.RLock()
	key := s.data.SessionKey
	s.mu.RUnlock()
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("solargo-session:" + exp))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// save writes data to the file through a temporary file, readable only by
// its owner.
func (s *Store) save(data fileData) error {
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("replace %s: %w", s.path, err)
	}
	return nil
}

// hashPassword encodes a PBKDF2 hash as
// pbkdf2-sha256$<iterations>$<salt>$<key>, salt and key in base64.
func hashPassword(password string) (string, error) {
	salt := randomBytes(saltBytes)
	key, err := pbkdf2.Key(sha256.New, password, salt, hashIterations, keyBytes)
	if err != nil {
		return "", err
	}
	enc := base64.RawStdEncoding
	return fmt.Sprintf("%s$%d$%s$%s", hashScheme, hashIterations, enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

func parseHash(encoded string) (int, []byte, []byte, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != hashScheme {
		return 0, nil, nil, errors.New("unknown password hash format")
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations < 1 {
		return 0, nil, nil, errors.New("bad password hash iterations")
	}
	enc := base64.RawStdEncoding
	salt, err := enc.DecodeString(parts[2])
	if err != nil {
		return 0, nil, nil, errors.New("bad password hash salt")
	}
	key, err := enc.DecodeString(parts[3])
	if err != nil || len(key) == 0 {
		return 0, nil, nil, errors.New("bad password hash key")
	}
	return iterations, salt, key, nil
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b) // never fails
	return b
}
