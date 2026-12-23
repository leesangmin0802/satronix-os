package auth

import (
	"database/sql"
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

	_, secondReady, err := s.LoginFrom(Username, fixturePassword, "", "192.168.64.99:51000")
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := s.ListSessions(ready)
	if err != nil || len(sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %+v err=%v", sessions, err)
	}
	remaining, revoked, err := s.RevokeOtherSessions(ready)
	if err != nil || revoked != 1 || len(remaining) != 1 || !remaining[0].Current {
		t.Fatalf("RevokeOtherSessions unexpected: remaining=%+v revoked=%d err=%v", remaining, revoked, err)
	}
	if s.Session(secondReady).Authenticated {
		t.Fatal("other session was not revoked")
	}
	if updated, err := s.UpdateAdminProfile(ready, "ops@satronix.local", "Primary NAS Admin"); err != nil || updated.Email != "ops@satronix.local" {
		t.Fatalf("UpdateAdminProfile failed: %+v err=%v", updated, err)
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

func TestSetupCompletedLifecycleAndLegacyMigration(t *testing.T) {
	// 1. Fresh DB keeps setupCompleted=false through initial password change until CompleteSetup, and Reset clears it.
	dir := filepath.Join(t.TempDir(), "fresh")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	st, tok, err := s.Login(Username, Username, "")
	if err != nil || !st.MustChangePassword || st.SetupCompleted {
		t.Fatalf("expected fresh state mustChange=true setup=false, got %+v err=%v", st, err)
	}
	if _, err := s.CompleteSetup(tok); !errors.Is(err, ErrInitialPasswordRequired) {
		t.Fatalf("CompleteSetup must fail before initial password change: %v", err)
	}
	st, ready, err := s.SetInitialPassword(tok, Username, fixturePassword)
	if err != nil || st.MustChangePassword || st.SetupCompleted {
		t.Fatalf("expected mustChange=false setup=false after step 1, got %+v err=%v", st, err)
	}
	done, err := s.CompleteSetup(ready)
	if err != nil || !done.SetupCompleted {
		t.Fatalf("CompleteSetup failed: %+v err=%v", done, err)
	}
	if err := s.ResetToInitial(); err != nil {
		t.Fatal(err)
	}
	afterReset, _, err := s.Login(Username, Username, "")
	if err != nil || !afterReset.MustChangePassword || afterReset.SetupCompleted {
		t.Fatalf("expected reset to clear setupCompleted, got %+v err=%v", afterReset, err)
	}
	_ = s.Close()

	// 2. Legacy DB without setup_completed column with must_change=0 migrates with setupCompleted=true.
	legacyDir := filepath.Join(t.TempDir(), "legacy")
	if err := os.MkdirAll(legacyDir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(legacyDir, "administrator.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	salt, hash, _ := passwordHash(fixturePassword)
	_, err = db.Exec(`CREATE TABLE administrator (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		salt BLOB NOT NULL CHECK (length(salt) = 16),
		password_hash BLOB NOT NULL CHECK (length(password_hash) = 32),
		must_change INTEGER NOT NULL CHECK (must_change IN (0, 1)),
		failed_attempts INTEGER NOT NULL DEFAULT 0,
		locked_until INTEGER NOT NULL DEFAULT 0
	)`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO administrator (id, salt, password_hash, must_change) VALUES (1, ?, ?, 0)`, salt, hash); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	migrated, err := Open(legacyDir)
	if err != nil {
		t.Fatal(err)
	}
	defer migrated.Close()
	migState, _, err := migrated.Login(Username, fixturePassword, "")
	if err != nil || migState.MustChangePassword || !migState.SetupCompleted {
		t.Fatalf("expected legacy upgraded account to have setupCompleted=true, got %+v err=%v", migState, err)
	}
}

func TestPerIPLockoutAndVerifyAdminPassword(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Unix(1800000000, 0)
	s.now = func() time.Time { return now }

	_, tok, err := s.LoginFrom(Username, Username, "", "192.168.64.10:12345")
	if err != nil {
		t.Fatal(err)
	}
	_, ready, err := s.SetInitialPassword(tok, Username, fixturePassword)
	if err != nil {
		t.Fatal(err)
	}

	// 5 failed attempts from one IP lock only that IP, not another client IP.
	for i := 1; i <= failureLimit; i++ {
		_, _, err := s.LoginFrom(Username, "wrong-password", "", "192.168.64.99:4000")
		if i < failureLimit && !errors.Is(err, ErrCredentials) {
			t.Fatalf("expected ErrCredentials at attempt %d, got %v", i, err)
		}
		if i == failureLimit {
			var locked LockedError
			if !errors.As(err, &locked) {
				t.Fatalf("expected IP lock at attempt %d, got %v", i, err)
			}
		}
	}
	if _, _, err := s.LoginFrom(Username, fixturePassword, "", "192.168.64.10:5000"); err != nil {
		t.Fatalf("attacker IP lockout must not block another client IP: %v", err)
	}

	// VerifyAdminPassword requires correct password and respects lockout.
	if err := s.VerifyAdminPassword(ready, ""); !errors.Is(err, ErrCredentials) {
		t.Fatalf("expected ErrCredentials for empty password, got %v", err)
	}
	if err := s.VerifyAdminPassword(ready, fixturePassword); err != nil {
		t.Fatalf("expected VerifyAdminPassword to succeed: %v", err)
	}
}
