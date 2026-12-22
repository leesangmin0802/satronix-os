package auth

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const fixturePassword = "test-fixture-password-only"

func TestPersistenceAndSessionRevocation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	state, initial, err := s.Login(Username, Username, "")
	if err != nil || !state.MustChangePassword {
		t.Fatalf("initial login: %v", err)
	}
	_, other, err := s.Login(Username, Username, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ChangePassword(initial, Username, fixturePassword); !errors.Is(err, ErrInitialPasswordRequired) {
		t.Fatalf("normal password change bypassed initial setup: %v", err)
	}
	state, ready, err := s.SetInitialPassword(initial, Username, fixturePassword)
	if err != nil || state.MustChangePassword {
		t.Fatalf("password change: %v", err)
	}
	if s.Session(initial).Authenticated || s.Session(other).Authenticated || !s.Session(ready).Authenticated {
		t.Fatal("password change must revoke old sessions")
	}
	if _, _, err := s.SetInitialPassword(initial, Username, "another-test-password-value"); !errors.Is(err, ErrSession) {
		t.Fatal("revoked session changed credentials")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Session(ready).Authenticated {
		t.Fatal("sessions must expire on restart")
	}
	if _, _, err := s.Login(Username, Username, ""); !errors.Is(err, ErrCredentials) {
		t.Fatal("default credentials still valid after restart")
	}
	state, ready, err = s.Login(Username, fixturePassword, "")
	if err != nil || state.MustChangePassword {
		t.Fatal("changed credentials were not persisted")
	}
	if _, _, err := s.SetInitialPassword(ready, fixturePassword, "another-test-password-value"); !errors.Is(err, ErrInitialPasswordCompleted) {
		t.Fatalf("completed initialization became accessible after reopening the database: %v", err)
	}
	file, err := os.Stat(filepath.Join(dir, "administrator.sqlite"))
	if err != nil || file.Mode().Perm() != 0600 {
		t.Fatal("administrator database must have private permissions")
	}
}

func TestLockoutPersistsAndExpires(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1800000000, 0)
	s.now = func() time.Time { return now }
	for i := 1; i <= failureLimit; i++ {
		_, _, err := s.Login(Username, "invalid-test-password", "")
		if i < failureLimit && !errors.Is(err, ErrCredentials) {
			t.Fatalf("failure %d: %v", i, err)
		}
		if i == failureLimit {
			var locked LockedError
			if !errors.As(err, &locked) {
				t.Fatalf("failure %d did not lock: %v", i, err)
			}
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.now = func() time.Time { return now }
	_, _, err = s.Login(Username, Username, "")
	var locked LockedError
	if !errors.As(err, &locked) || locked.RetryAfter <= 0 {
		t.Fatal("lockout did not persist")
	}
	now = now.Add(lockDuration)
	if _, _, err := s.Login(Username, Username, ""); err != nil {
		t.Fatalf("lockout did not expire: %v", err)
	}
}

func TestSessionTimeoutAndWrongCurrentPassword(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Unix(1800000000, 0)
	s.now = func() time.Time { return now }
	_, token, err := s.Login(Username, Username, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SetInitialPassword(token, "wrong", fixturePassword); !errors.Is(err, ErrCredentials) {
		t.Fatal("wrong current password was accepted")
	}
	now = now.Add(sessionIdle)
	if s.Session(token).Authenticated {
		t.Fatal("idle session did not expire")
	}
	_, token, err = s.Login(Username, Username, "")
	if err != nil {
		t.Fatal(err)
	}
	for i := time.Duration(0); i < sessionLifetime; i += 15 * time.Minute {
		if !s.Session(token).Authenticated {
			t.Fatal("active session expired too early")
		}
		now = now.Add(15 * time.Minute)
	}
	if s.Session(token).Authenticated {
		t.Fatal("active session did not expire after absolute lifetime")
	}
}

func TestActiveClientIPTracking(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, tok, err := s.Login("admin", "admin", "")
	if err != nil {
		t.Fatal(err)
	}
	s.RecordClientIP(tok, "[::ffff:192.168.64.1]:54321")
	clients := s.ActiveClients()
	if len(clients) != 1 || clients[0].IP != "192.168.64.1" || clients[0].Username != "admin" {
		t.Fatalf("unexpected active clients: %+v", clients)
	}
}

func TestResetToInitialReopensFirstLogin(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	_, initial, err := s.Login(Username, Username, "")
	if err != nil {
		t.Fatal(err)
	}
	_, ready, err := s.SetInitialPassword(initial, Username, fixturePassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SetInitialPassword(ready, fixturePassword, "another-password-15"); !errors.Is(err, ErrInitialPasswordCompleted) {
		t.Fatalf("expected ErrInitialPasswordCompleted before reset, got %v", err)
	}

	if err := s.ResetToInitial(); err != nil {
		t.Fatal(err)
	}
	if s.Session(ready).Authenticated {
		t.Fatal("reset must revoke all active sessions")
	}
	if _, _, err := s.Login(Username, fixturePassword, ""); !errors.Is(err, ErrCredentials) {
		t.Fatal("old password remained valid after reset")
	}
	state, resetTok, err := s.Login(Username, Username, "")
	if err != nil || !state.MustChangePassword {
		t.Fatalf("expected must-change login with admin/admin after reset, got %+v err=%v", state, err)
	}
	if _, _, err := s.SetInitialPassword(resetTok, Username, fixturePassword); err != nil {
		t.Fatalf("expected initial password endpoint reopened after reset: %v", err)
	}
}
