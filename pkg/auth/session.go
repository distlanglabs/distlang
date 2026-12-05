package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

var ErrNotLoggedIn = errors.New("not logged in; run `distlang helpers login`")

type Session struct {
	AuthBaseURL  string    `json:"auth_base_url"`
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	User         User      `json:"user"`
}

func SessionPath() (string, error) {
	return sessionPathForBaseURL(ResolveBaseURL())
}

func sessionPathForBaseURL(baseURL string) (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	return filepath.Join(configDir, "distlang", sessionFileName(baseURL)), nil
}

func LoadSession() (Session, error) {
	path, err := sessionPathForBaseURL(ResolveBaseURL())
	if err != nil {
		return Session{}, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Session{}, ErrNotLoggedIn
		}
		return Session{}, fmt.Errorf("read session: %w", err)
	}

	var session Session
	if err := json.Unmarshal(data, &session); err != nil {
		return Session{}, fmt.Errorf("decode session: %w", err)
	}
	if session.AuthBaseURL == "" {
		session.AuthBaseURL = ResolveBaseURL()
	}
	return session, nil
}

func SaveSession(session Session) error {
	unlock, err := lockSession()
	if err != nil {
		return err
	}
	defer unlock()
	return saveSessionUnlocked(session)
}

func saveSessionUnlocked(session Session) error {
	if session.AuthBaseURL == "" {
		session.AuthBaseURL = ResolveBaseURL()
	}
	path, err := sessionPathForBaseURL(session.AuthBaseURL)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}

	data, err := json.MarshalIndent(session, "", "  ")
	if err != nil {
		return fmt.Errorf("encode session: %w", err)
	}

	file, err := os.CreateTemp(filepath.Dir(path), ".auth-session-*")
	if err != nil {
		return fmt.Errorf("create temporary session: %w", err)
	}
	defer os.Remove(file.Name())
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return fmt.Errorf("secure temporary session: %w", err)
	}
	if _, err := file.Write(append(data, '\n')); err != nil {
		file.Close()
		return fmt.Errorf("write session: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close session: %w", err)
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("replace session: %w", err)
	}
	return nil
}

func ClearSession() error {
	unlock, err := lockSession()
	if err != nil {
		return err
	}
	defer unlock()
	return clearSessionUnlocked()
}

func clearSessionUnlocked() error {
	path, err := sessionPathForBaseURL(ResolveBaseURL())
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("clear session: %w", err)
	}
	return nil
}

// Serialize token rotation across CLI processes. The lock file is never
// removed, so another process cannot accidentally acquire a different inode.
func lockSession() (func(), error) {
	path, err := SessionPath()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create config dir: %w", err)
	}
	lock := flock.New(path + ".lock")
	if err := lock.Lock(); err != nil {
		return nil, fmt.Errorf("lock auth session: %w", err)
	}
	return func() { _ = lock.Unlock() }, nil
}

func sessionFileName(baseURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Host == "" {
		return "auth-default.json"
	}
	replacer := strings.NewReplacer(":", "-", "/", "-", "\\", "-")
	host := replacer.Replace(parsed.Host)
	return fmt.Sprintf("auth-%s.json", host)
}

func (s Session) NeedsRefresh(now time.Time) bool {
	if s.AccessToken == "" || s.RefreshToken == "" {
		return true
	}
	if s.ExpiresAt.IsZero() {
		return true
	}
	return !s.ExpiresAt.After(now.Add(30 * time.Second))
}
