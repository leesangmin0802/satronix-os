// Package auth manages the web administrator account and server-side sessions.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	_ "modernc.org/sqlite"
)

const (
	Username          = "admin"
	MinPasswordLength = 15
	MaxPasswordLength = 128
	failureLimit      = 5
	lockDuration      = 60 * time.Second
	sessionLifetime   = 12 * time.Hour
	sessionIdle       = 30 * time.Minute
	saltLength        = 16
	hashLength        = 32
)

var (
	ErrCredentials              = errors.New("invalid credentials")
	ErrPassword                 = errors.New("invalid new password")
	ErrSession                  = errors.New("authentication required")
	ErrInitialPasswordRequired  = errors.New("initial password change required")
	ErrInitialPasswordCompleted = errors.New("initial password change already completed")
	ErrSetupRequired            = errors.New("initial setup required")
	ErrInvalidProfile           = errors.New("invalid profile fields")
	emailPattern                = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
)

type LockedError struct{ RetryAfter int }

func (e LockedError) Error() string { return "login temporarily locked" }

// SessionInfo is safe to send to the web UI. Session tokens are only sent in cookies.
type SessionInfo struct {
	Authenticated      bool   `json:"authenticated"`
	Username           string `json:"username,omitempty"`
	Email              string `json:"email,omitempty"`
	Description        string `json:"description,omitempty"`
	MustChangePassword bool   `json:"mustChangePassword"`
	SetupCompleted     bool   `json:"setupCompleted"`
	FileUser           bool   `json:"fileUser,omitempty"`
	Revision           string `json:"-"`
}

type ActiveSession struct {
	ID       string    `json:"id"`
	IP       string    `json:"ip"`
	Created  time.Time `json:"created"`
	LastSeen time.Time `json:"lastSeen"`
	Current  bool      `json:"current"`
}

type account struct {
	salt, hash         []byte
	mustChange         bool
	setupCompleted     bool
	failures           int
	lockedUntil        int64
	email, description string
}

type session struct {
	mustChange     bool
	setupCompleted bool
	username       string
	revision       string
	clientIP       string
	created        time.Time
	lastSeen       time.Time
}

type ActiveClient struct {
	IP       string    `json:"ip"`
	Username string    `json:"username"`
	LastSeen time.Time `json:"lastSeen"`
}

type ipAttempt struct {
	failures    int
	lockedUntil int64
	lastSeen    int64
}

type Service struct {
	db             *sql.DB
	mu             sync.Mutex
	sessions       map[[32]byte]session
	ipAttempts     map[string]ipAttempt
	now            func() time.Time
	FileLogin      func(string, string) (string, error)
	OnLoginFailure func(string)
}

// Open creates the administrator database if needed. The initial, documented
// credential is forced to change before any management API can be used.
func Open(stateDir string) (*Service, error) {
	if err := os.MkdirAll(stateDir, 0700); err != nil {
		return nil, err
	}
	directory, err := os.Stat(stateDir)
	if err != nil {
		return nil, err
	}
	if directory.Mode().Perm()&0077 != 0 {
		return nil, errors.New("administrator state directory must be private (0700)")
	}
	path := filepath.Join(stateDir, "administrator.sqlite")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Service{db: db, sessions: make(map[[32]byte]session), ipAttempts: make(map[string]ipAttempt), now: time.Now}
	if err := s.initialize(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Service) initialize() error {
	if _, err := s.db.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		return err
	}
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS administrator (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		salt BLOB NOT NULL CHECK (length(salt) = 16),
		password_hash BLOB NOT NULL CHECK (length(password_hash) = 32),
		must_change INTEGER NOT NULL CHECK (must_change IN (0, 1)),
		setup_completed INTEGER NOT NULL DEFAULT 0 CHECK (setup_completed IN (0, 1)),
		failed_attempts INTEGER NOT NULL DEFAULT 0,
		locked_until INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		return err
	}
	hasSetupCol, err := s.hasColumn("administrator", "setup_completed")
	if err != nil {
		return err
	}
	if !hasSetupCol {
		if _, err := s.db.Exec(`ALTER TABLE administrator ADD COLUMN setup_completed INTEGER NOT NULL DEFAULT 0 CHECK (setup_completed IN (0, 1))`); err != nil {
			return err
		}
		if _, err := s.db.Exec(`UPDATE administrator SET setup_completed = 1 WHERE id = 1 AND must_change = 0`); err != nil {
			return err
		}
	}
	for _, col := range []string{"email", "description"} {
		hasCol, err := s.hasColumn("administrator", col)
		if err != nil {
			return err
		}
		if !hasCol {
			if _, err := s.db.Exec(`ALTER TABLE administrator ADD COLUMN ` + col + ` TEXT NOT NULL DEFAULT ''`); err != nil {
				return err
			}
		}
	}
	var exists int
	if err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM administrator WHERE id = 1)`).Scan(&exists); err != nil {
		return err
	}
	if exists == 1 {
		return nil
	}
	salt, hash, err := passwordHash(Username)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT OR IGNORE INTO administrator (id, salt, password_hash, must_change, setup_completed) VALUES (1, ?, ?, 1, 0)`, salt, hash)
	return err
}

func (s *Service) hasColumn(table, column string) (bool, error) {
	rows, err := s.db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (s *Service) Close() error { return s.db.Close() }

func passwordHash(password string) ([]byte, []byte, error) {
	salt := make([]byte, saltLength)
	if _, err := rand.Read(salt); err != nil {
		return nil, nil, err
	}
	return salt, derive(password, salt), nil
}

func derive(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 2, 32*1024, 1, hashLength)
}

func (a account) verifies(password string) bool {
	return subtle.ConstantTimeCompare(derive(password, a.salt), a.hash) == 1
}

func validNewPassword(password string) bool {
	length := utf8.RuneCountInString(password)
	return utf8.ValidString(password) && length >= MinPasswordLength && length <= MaxPasswordLength && password != Username
}

func (s *Service) readAccount() (account, error) {
	var a account
	err := s.db.QueryRow(`SELECT salt, password_hash, must_change, setup_completed, failed_attempts, locked_until, email, description FROM administrator WHERE id = 1`).Scan(&a.salt, &a.hash, &a.mustChange, &a.setupCompleted, &a.failures, &a.lockedUntil, &a.email, &a.description)
	return a, err
}

func (s *Service) checkLock(a *account) error {
	now := s.now().Unix()
	if a.lockedUntil > now {
		return LockedError{RetryAfter: int(a.lockedUntil - now)}
	}
	if a.lockedUntil != 0 {
		a.failures, a.lockedUntil = 0, 0
	}
	return nil
}

func (s *Service) failed(a account) error {
	a.failures++
	if a.failures >= failureLimit {
		a.lockedUntil = s.now().Add(lockDuration).Unix()
	}
	if _, err := s.db.Exec(`UPDATE administrator SET failed_attempts = ?, locked_until = ? WHERE id = 1`, a.failures, a.lockedUntil); err != nil {
		return err
	}
	if a.lockedUntil != 0 {
		return LockedError{RetryAfter: int(lockDuration.Seconds())}
	}
	return ErrCredentials
}

func newToken() (string, error) {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func keyFor(token string) [32]byte { return sha256.Sum256([]byte(token)) }

func info(mustChange, setupCompleted bool) SessionInfo {
	return SessionInfo{Authenticated: true, Username: Username, MustChangePassword: mustChange, SetupCompleted: setupCompleted}
}

func (s *Service) expired(value session, now time.Time) bool {
	return !now.Before(value.created.Add(sessionLifetime)) || !now.Before(value.lastSeen.Add(sessionIdle))
}

func (s *Service) setSession(token string, mustChange, setupCompleted bool) {
	now := s.now()
	for key, value := range s.sessions {
		if s.expired(value, now) {
			delete(s.sessions, key)
		}
	}
	s.sessions[keyFor(token)] = session{mustChange: mustChange, setupCompleted: setupCompleted, username: Username, created: now, lastSeen: now}
}

// sessionLocked assumes s.mu is held and refreshes the authenticated session's idle timeout.
func (s *Service) sessionLocked(token string) (session, bool) {
	if len(token) != 43 {
		return session{}, false
	}
	key := keyFor(token)
	value, ok := s.sessions[key]
	if !ok {
		return session{}, false
	}
	now := s.now()
	if s.expired(value, now) {
		delete(s.sessions, key)
		return session{}, false
	}
	value.lastSeen = now
	s.sessions[key] = value
	return value, true
}

func (s *Service) Session(token string) SessionInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.sessionLocked(token)
	if !ok {
		return SessionInfo{}
	}
	if value.username != Username {
		return SessionInfo{Authenticated: true, Username: value.username, SetupCompleted: true, FileUser: true, Revision: value.revision}
	}
	res := info(value.mustChange, value.setupCompleted)
	if a, err := s.readAccount(); err == nil {
		res.Email = a.email
		res.Description = a.description
	}
	return res
}

func validProfileField(value string, maxLen int, isEmail bool) bool {
	if len(value) > maxLen || !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	if isEmail && value != "" && !emailPattern.MatchString(value) {
		return false
	}
	return true
}

func (s *Service) UpdateAdminProfile(token, email, description string) (SessionInfo, error) {
	email = strings.TrimSpace(email)
	description = strings.TrimSpace(description)
	if !validProfileField(email, 128, true) || !validProfileField(description, 200, false) {
		return SessionInfo{}, ErrInvalidProfile
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.sessionLocked(token)
	if !ok || value.username != Username {
		return SessionInfo{}, ErrSession
	}
	if _, err := s.db.Exec(`UPDATE administrator SET email = ?, description = ? WHERE id = 1`, email, description); err != nil {
		return SessionInfo{}, err
	}
	res := info(value.mustChange, value.setupCompleted)
	res.Email = email
	res.Description = description
	return res, nil
}

func (s *Service) listSessionsLocked(currentKey [32]byte, username string) []ActiveSession {
	now := s.now()
	result := []ActiveSession{}
	for key, sess := range s.sessions {
		if s.expired(sess, now) {
			delete(s.sessions, key)
			continue
		}
		if sess.username != username {
			continue
		}
		result = append(result, ActiveSession{
			ID:       hex.EncodeToString(key[:6]),
			IP:       sess.clientIP,
			Created:  sess.created,
			LastSeen: sess.lastSeen,
			Current:  key == currentKey,
		})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Current != result[j].Current {
			return result[i].Current
		}
		return result[i].LastSeen.After(result[j].LastSeen)
	})
	return result
}

func (s *Service) ListSessions(token string) ([]ActiveSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.sessionLocked(token)
	if !ok {
		return nil, ErrSession
	}
	return s.listSessionsLocked(keyFor(token), value.username), nil
}

func (s *Service) RevokeOtherSessions(token string) ([]ActiveSession, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.sessionLocked(token)
	if !ok {
		return nil, 0, ErrSession
	}
	currentKey := keyFor(token)
	revoked := 0
	for key, sess := range s.sessions {
		if sess.username == value.username && key != currentKey {
			delete(s.sessions, key)
			revoked++
		}
	}
	return s.listSessionsLocked(currentKey, value.username), revoked, nil
}

func (s *Service) RevokeUserSessions(username string) int {
	if username == "" {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	revoked := 0
	for key, sess := range s.sessions {
		if sess.username == username {
			delete(s.sessions, key)
			revoked++
		}
	}
	return revoked
}

func NormalizeClientIP(remoteAddr string) string {
	trimmed := strings.TrimSpace(remoteAddr)
	if trimmed == "" {
		return ""
	}
	if addrPort, err := netip.ParseAddrPort(trimmed); err == nil {
		return addrPort.Addr().Unmap().String()
	}
	if addr, err := netip.ParseAddr(trimmed); err == nil {
		return addr.Unmap().String()
	}
	return ""
}

func (s *Service) RecordClientIP(token, remoteAddr string) {
	ip := NormalizeClientIP(remoteAddr)
	if ip == "" || len(token) != 43 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := keyFor(token)
	value, ok := s.sessions[key]
	if !ok {
		return
	}
	now := s.now()
	if s.expired(value, now) {
		delete(s.sessions, key)
		return
	}
	value.clientIP = ip
	value.lastSeen = now
	s.sessions[key] = value
}

func (s *Service) ActiveClients() []ActiveClient {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	byKey := map[string]ActiveClient{}
	for key, value := range s.sessions {
		if s.expired(value, now) {
			delete(s.sessions, key)
			continue
		}
		if value.clientIP == "" {
			continue
		}
		k := value.clientIP + "|" + value.username
		existing, ok := byKey[k]
		if !ok || value.lastSeen.After(existing.LastSeen) {
			byKey[k] = ActiveClient{IP: value.clientIP, Username: value.username, LastSeen: value.lastSeen}
		}
	}
	result := make([]ActiveClient, 0, len(byKey))
	for _, item := range byKey {
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool {
		if !result[i].LastSeen.Equal(result[j].LastSeen) {
			return result[i].LastSeen.After(result[j].LastSeen)
		}
		return result[i].IP < result[j].IP
	})
	return result
}

func (s *Service) checkIPLockLocked(ip string) error {
	if ip == "" {
		return nil
	}
	now := s.now().Unix()
	for k, v := range s.ipAttempts {
		if now-v.lastSeen > 600 && v.lockedUntil <= now {
			delete(s.ipAttempts, k)
		}
	}
	attempt, ok := s.ipAttempts[ip]
	if !ok {
		return nil
	}
	if attempt.lockedUntil > now {
		return LockedError{RetryAfter: int(attempt.lockedUntil - now)}
	}
	if attempt.lockedUntil != 0 {
		delete(s.ipAttempts, ip)
	}
	return nil
}

func (s *Service) recordIPFailureLocked(ip string) error {
	if ip == "" {
		return ErrCredentials
	}
	now := s.now().Unix()
	attempt := s.ipAttempts[ip]
	if attempt.lockedUntil != 0 && attempt.lockedUntil <= now {
		attempt = ipAttempt{}
	}
	attempt.failures++
	attempt.lastSeen = now
	if attempt.failures >= failureLimit {
		attempt.lockedUntil = s.now().Add(lockDuration).Unix()
		s.ipAttempts[ip] = attempt
		return LockedError{RetryAfter: int(lockDuration.Seconds())}
	}
	s.ipAttempts[ip] = attempt
	return ErrCredentials
}

func (s *Service) Login(username, password, previousToken string) (SessionInfo, string, error) {
	return s.LoginFrom(username, password, previousToken, "")
}

func (s *Service) LoginFrom(username, password, previousToken, remoteAddr string) (SessionInfo, string, error) {
	ip := NormalizeClientIP(remoteAddr)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkIPLockLocked(ip); err != nil {
		log.Printf("auth: login blocked by ip rate limit ip=%q", ip)
		return SessionInfo{}, "", err
	}
	a, err := s.readAccount()
	if err != nil {
		return SessionInfo{}, "", err
	}
	if username != Username && s.FileLogin != nil && !a.mustChange {
		revision, err := s.FileLogin(username, password)
		if err != nil {
			if errors.Is(err, ErrCredentials) && ip != "" {
				err = s.recordIPFailureLocked(ip)
			}
			log.Printf("auth: file user login failed user=%q ip=%q", username, ip)
			return SessionInfo{}, "", err
		}
		token, err := newToken()
		if err != nil {
			return SessionInfo{}, "", err
		}
		delete(s.ipAttempts, ip)
		delete(s.sessions, keyFor(previousToken))
		s.setSession(token, false, true)
		value := s.sessions[keyFor(token)]
		value.username = username
		value.revision = revision
		s.sessions[keyFor(token)] = value
		log.Printf("auth: file user login succeeded user=%q ip=%q", username, ip)
		return SessionInfo{Authenticated: true, Username: username, SetupCompleted: true, FileUser: true, Revision: revision}, token, nil
	}
	if ip == "" {
		if err := s.checkLock(&a); err != nil {
			return SessionInfo{}, "", err
		}
	}
	// Hash even when the username differs so invalid credentials have comparable timing.
	if !a.verifies(password) || username != Username {
		if ip != "" {
			failErr := s.recordIPFailureLocked(ip)
			log.Printf("auth: admin login failed user=%q ip=%q locked=%t", username, ip, !errors.Is(failErr, ErrCredentials))
			return SessionInfo{}, "", failErr
		}
		return SessionInfo{}, "", s.failed(a)
	}
	token, err := newToken()
	if err != nil {
		return SessionInfo{}, "", err
	}
	if ip == "" {
		if _, err := s.db.Exec(`UPDATE administrator SET failed_attempts = 0, locked_until = 0 WHERE id = 1`); err != nil {
			return SessionInfo{}, "", err
		}
	} else {
		delete(s.ipAttempts, ip)
	}
	delete(s.sessions, keyFor(previousToken))
	s.setSession(token, a.mustChange, a.setupCompleted)
	log.Printf("auth: admin login succeeded ip=%q mustChange=%t", ip, a.mustChange)
	return info(a.mustChange, a.setupCompleted), token, nil
}

// VerifyAdminPassword confirms the administrator's current password before sensitive actions such as system reset.
func (s *Service) VerifyAdminPassword(token, password string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.sessionLocked(token)
	if !ok || value.username != Username {
		return ErrSession
	}
	a, err := s.readAccount()
	if err != nil {
		return err
	}
	if a.mustChange {
		return ErrInitialPasswordRequired
	}
	if err := s.checkLock(&a); err != nil {
		return err
	}
	if password == "" || !a.verifies(password) {
		return s.failed(a)
	}
	if a.failures != 0 || a.lockedUntil != 0 {
		if _, err := s.db.Exec(`UPDATE administrator SET failed_attempts = 0, locked_until = 0 WHERE id = 1`); err != nil {
			return err
		}
	}
	return nil
}

// SetInitialPassword completes the one-time setup for a newly initialized account.
func (s *Service) SetInitialPassword(token, current, replacement string) (SessionInfo, string, error) {
	return s.changePassword(token, current, replacement, true)
}

func (s *Service) ChangePassword(token, current, replacement string) (SessionInfo, string, error) {
	return s.changePassword(token, current, replacement, false)
}

func (s *Service) changePassword(token, current, replacement string, initial bool) (SessionInfo, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.sessionLocked(token)
	if !ok || value.username != Username {
		return SessionInfo{}, "", ErrSession
	}
	a, err := s.readAccount()
	if err != nil {
		return SessionInfo{}, "", err
	}
	// Only the persisted account state can permit the one-time operation.
	if value.mustChange != a.mustChange {
		delete(s.sessions, keyFor(token))
		return SessionInfo{}, "", ErrSession
	}
	if a.mustChange != initial {
		if a.mustChange {
			return SessionInfo{}, "", ErrInitialPasswordRequired
		}
		return SessionInfo{}, "", ErrInitialPasswordCompleted
	}
	if !validNewPassword(replacement) || replacement == current {
		return SessionInfo{}, "", ErrPassword
	}
	if err := s.checkLock(&a); err != nil {
		return SessionInfo{}, "", err
	}
	if !a.verifies(current) {
		return SessionInfo{}, "", s.failed(a)
	}
	salt, hash, err := passwordHash(replacement)
	if err != nil {
		return SessionInfo{}, "", err
	}
	newSession, err := newToken()
	if err != nil {
		return SessionInfo{}, "", err
	}
	result, err := s.db.Exec(`UPDATE administrator SET salt = ?, password_hash = ?, must_change = 0, failed_attempts = 0, locked_until = 0 WHERE id = 1 AND must_change = ? AND password_hash = ?`, salt, hash, initial, a.hash)
	if err != nil {
		return SessionInfo{}, "", err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return SessionInfo{}, "", err
	}
	if changed != 1 {
		delete(s.sessions, keyFor(token))
		return SessionInfo{}, "", ErrSession
	}
	clear(s.sessions)
	s.setSession(newSession, false, a.setupCompleted)
	return info(false, a.setupCompleted), newSession, nil
}

func (s *Service) Logout(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, keyFor(token))
}

// ResetToInitial restores the default initial credential and forces password rotation and wizard setup on next login.
func (s *Service) ResetToInitial() error {
	salt, hash, err := passwordHash(Username)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.Exec(
		`UPDATE administrator SET salt = ?, password_hash = ?, must_change = 1, setup_completed = 0, failed_attempts = 0, locked_until = 0 WHERE id = 1`,
		salt, hash,
	); err != nil {
		return err
	}
	clear(s.sessions)
	return nil
}

// CompleteSetup marks the initial configuration wizard as finished once initial password rotation is done.
func (s *Service) CompleteSetup(token string) (SessionInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.sessionLocked(token)
	if !ok || value.username != Username {
		return SessionInfo{}, ErrSession
	}
	a, err := s.readAccount()
	if err != nil {
		return SessionInfo{}, err
	}
	if a.mustChange {
		return SessionInfo{}, ErrInitialPasswordRequired
	}
	if _, err := s.db.Exec(`UPDATE administrator SET setup_completed = 1 WHERE id = 1`); err != nil {
		return SessionInfo{}, err
	}
	for k, sess := range s.sessions {
		if sess.username == Username {
			sess.setupCompleted = true
			s.sessions[k] = sess
		}
	}
	return info(false, true), nil
}
