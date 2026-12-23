//go:build linux

package filemanager

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/sharing"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/sys/unix"
)

const SFTPPort = 2222

type SFTPManager struct {
	mu          sync.Mutex
	db          *sql.DB
	shares      *sharing.Manager
	signer      ssh.Signer
	enabled     bool
	port        int
	listener    net.Listener
	connections map[net.Conn]bool
	OnChange    func(context.Context)
}

func OpenSFTP(dir string, shares *sharing.Manager) (*SFTPManager, error) {
	file, err := os.OpenFile(filepath.Join(dir, "sftp.sqlite"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	file.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, "sftp.sqlite"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	m := &SFTPManager{db: db, shares: shares, port: SFTPPort, connections: map[net.Conn]bool{}}
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS settings(id INTEGER PRIMARY KEY CHECK(id=1),enabled INTEGER NOT NULL)`); err == nil {
		_, _ = db.Exec(`ALTER TABLE settings ADD COLUMN port INTEGER NOT NULL DEFAULT 2222`)
		if _, err = db.Exec(`INSERT OR IGNORE INTO settings(id,enabled,port) VALUES(1,0,2222)`); err == nil {
			err = db.QueryRow(`SELECT enabled, port FROM settings WHERE id=1`).Scan(&m.enabled, &m.port)
		}
	}
	if m.port <= 0 {
		m.port = SFTPPort
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	keyPath := filepath.Join(dir, "sftp_host_ed25519_key")
	key, err := os.ReadFile(keyPath)
	if os.IsNotExist(err) {
		_, private, genErr := ed25519.GenerateKey(rand.Reader)
		if genErr != nil {
			db.Close()
			return nil, genErr
		}
		block, genErr := ssh.MarshalPrivateKey(private, "")
		if genErr != nil {
			db.Close()
			return nil, genErr
		}
		key = pem.EncodeToMemory(block)
		err = os.WriteFile(keyPath, key, 0600)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	m.signer, err = ssh.ParsePrivateKey(key)
	if err != nil {
		db.Close()
		return nil, err
	}
	if m.enabled {
		_ = m.start()
	}
	return m, nil
}
func (m *SFTPManager) startPort(port int) error {
	if m.listener != nil {
		return nil
	}
	listener, err := net.Listen("tcp", ":"+strconv.Itoa(port))
	if err != nil {
		return storage.Failed("sftp_port_unavailable")
	}
	m.listener = listener
	go m.accept(listener)
	return nil
}
func (m *SFTPManager) start() error {
	return m.startPort(m.port)
}
func (m *SFTPManager) stop() {
	if m.listener != nil {
		m.listener.Close()
		m.listener = nil
	}
	for c := range m.connections {
		c.Close()
	}
}
func (m *SFTPManager) SetEnabled(enabled bool) error {
	return m.SetSettings(enabled, 0)
}
func (m *SFTPManager) SetSettings(enabled bool, port int) error {
	m.mu.Lock()
	targetPort := m.port
	if port > 0 {
		if !ValidSFTPPort(port) {
			m.mu.Unlock()
			return storage.Failed("sftp_invalid_port")
		}
		targetPort = port
	}
	prevEnabled := m.enabled
	prevPort := m.port
	if enabled {
		if m.listener != nil && targetPort != prevPort {
			m.stop()
		}
		if err := m.startPort(targetPort); err != nil {
			if prevEnabled {
				_ = m.startPort(prevPort)
			}
			m.mu.Unlock()
			return err
		}
	}
	if _, err := m.db.Exec(`UPDATE settings SET enabled=?, port=? WHERE id=1`, enabled, targetPort); err != nil {
		if enabled && !prevEnabled {
			m.stop()
		} else if enabled && prevEnabled && targetPort != prevPort {
			m.stop()
			_ = m.startPort(prevPort)
		}
		m.mu.Unlock()
		return storage.Failed("sftp_unavailable")
	}
	m.enabled = enabled
	m.port = targetPort
	if !enabled {
		m.stop()
	}
	onChange := m.OnChange
	m.mu.Unlock()
	if onChange != nil && (enabled != prevEnabled || targetPort != prevPort) {
		onChange(context.Background())
	}
	return nil
}
func (m *SFTPManager) Status() SFTPStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return SFTPStatus{Enabled: m.enabled, Active: m.listener != nil, Port: m.port, Fingerprint: ssh.FingerprintSHA256(m.signer.PublicKey())}
}
func (m *SFTPManager) Close() { m.mu.Lock(); defer m.mu.Unlock(); m.stop(); m.db.Close() }
func (m *SFTPManager) accept(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		m.mu.Lock()
		if listener != m.listener || len(m.connections) >= 16 {
			m.mu.Unlock()
			conn.Close()
			continue
		}
		m.connections[conn] = true
		m.mu.Unlock()
		go func() {
			defer func() { conn.Close(); m.mu.Lock(); delete(m.connections, conn); m.mu.Unlock() }()
			m.serve(conn)
		}()
	}
}
func (m *SFTPManager) serve(conn net.Conn) {
	config := &ssh.ServerConfig{MaxAuthTries: 5, PasswordCallback: func(meta ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
		id, err := m.shares.Authenticate(meta.User(), string(password))
		if err != nil {
			return nil, errors.New("authentication failed")
		}
		return &ssh.Permissions{Extensions: map[string]string{"user": id.Username, "revision": id.Revision}}, nil
	}}
	config.AddHostKey(m.signer)
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	server, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	defer server.Close()
	_ = conn.SetDeadline(time.Time{})
	go ssh.DiscardRequests(requests)
	identity := sharing.Identity{Username: server.Permissions.Extensions["user"], Revision: server.Permissions.Extensions["revision"]}
	for next := range channels {
		if next.ChannelType() != "session" {
			next.Reject(ssh.UnknownChannelType, "SFTP session only")
			continue
		}
		channel, reqs, err := next.Accept()
		if err != nil {
			return
		}
		defer channel.Close()
		for req := range reqs {
			var payload struct{ Name string }
			if req.Type != "subsystem" || ssh.Unmarshal(req.Payload, &payload) != nil || payload.Name != "sftp" {
				req.Reply(false, nil)
				continue
			}
			req.Reply(true, nil)
			go ssh.DiscardRequests(reqs)
			handler := &sftpFiles{manager: m, identity: identity}
			session := sftp.NewRequestServer(channel, sftp.Handlers{FileGet: handler, FilePut: handler, FileCmd: handler, FileList: handler})
			_ = session.Serve()
			_ = session.Close()
			return
		}
		return
	}
}
func SFTPHandler(m *SFTPManager) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /sftp", func(w http.ResponseWriter, r *http.Request) {
		if m == nil {
			Reply(w, nil, storage.Failed("sftp_unavailable"))
			return
		}
		Reply(w, m.Status(), nil)
	})
	mux.HandleFunc("PUT /sftp/settings", func(w http.ResponseWriter, r *http.Request) {
		if m == nil {
			Reply(w, nil, storage.Failed("sftp_unavailable"))
			return
		}
		var body struct {
			Enabled *bool `json:"enabled"`
			Port    *int  `json:"port"`
		}
		if !decode(w, r, &body) {
			return
		}
		if body.Enabled == nil && body.Port == nil {
			Reply(w, nil, storage.Failed("invalid_request"))
			return
		}
		enabled := m.Status().Enabled
		if body.Enabled != nil {
			enabled = *body.Enabled
		}
		port := 0
		if body.Port != nil {
			port = *body.Port
		}
		err := m.SetSettings(enabled, port)
		Reply(w, m.Status(), err)
	})
	return mux
}

type sftpFiles struct {
	manager  *SFTPManager
	identity sharing.Identity
}

func (h *sftpFiles) allowed(id string, write bool) bool {
	h.manager.mu.Lock()
	enabled := h.manager.enabled
	h.manager.mu.Unlock()
	return enabled && h.manager.shares.CheckAccessService(h.identity, id, write, "sftp")
}
func (h *sftpFiles) resolve(ctx context.Context, filename string, write bool) (*access, string, error) {
	trimmed := strings.TrimPrefix(filename, "/")
	first, relative, _ := strings.Cut(trimmed, "/")
	if !sharing.ValidShare(first) || !ValidPath(relative) || !allowedPath(WithIdentity(ctx, h.identity), relative) {
		return nil, "", sftp.ErrSSHFxPermissionDenied
	}
	for _, item := range h.manager.shares.SharesForService(ctx, h.identity, "sftp") {
		if item.Share.Name != first {
			continue
		}
		if write && !item.Writable || !h.allowed(item.Share.ID, write) {
			return nil, "", sftp.ErrSSHFxPermissionDenied
		}
		fd, gid, err := openShare(item.Share, item.Volume)
		if err != nil {
			return nil, "", sftpError(err)
		}
		a := &access{Context: WithIdentity(ctx, h.identity), root: fd, gid: gid, share: item.Share, write: item.Writable, close: func() { unix.Close(fd) }}
		return a, relative, nil
	}
	return nil, "", sftp.ErrSSHFxPermissionDenied
}
func sftpError(err error) error {
	if err == nil {
		return nil
	}
	switch storage.ErrorCode(err) {
	case "file_not_found":
		return sftp.ErrSSHFxNoSuchFile
	case "file_unsafe", "file_read_only", "file_invalid_path", "file_share_unavailable":
		return sftp.ErrSSHFxPermissionDenied
	}
	return sftp.ErrSSHFxFailure
}

type sftpHandle struct {
	file    *os.File
	access  *access
	handler *sftpFiles
	append  bool
}

func (h *sftpHandle) ReadAt(b []byte, offset int64) (int, error) {
	if !h.handler.allowed(h.access.share.ID, false) {
		return 0, sftp.ErrSSHFxPermissionDenied
	}
	return h.file.ReadAt(b, offset)
}
func (h *sftpHandle) WriteAt(b []byte, offset int64) (int, error) {
	if !h.handler.allowed(h.access.share.ID, true) {
		return 0, sftp.ErrSSHFxPermissionDenied
	}
	if h.append {
		n, err := h.file.Write(b)
		return n, err
	}
	return h.file.WriteAt(b, offset)
}
func (h *sftpHandle) Close() error { defer h.access.close(); return h.file.Close() }
func (h *sftpFiles) Fileread(r *sftp.Request) (io.ReaderAt, error) {
	a, relative, err := h.resolve(r.Context(), r.Filepath, false)
	if err != nil {
		return nil, err
	}
	file, err := a.readFile(relative)
	if err != nil {
		a.close()
		return nil, sftpError(err)
	}
	return &sftpHandle{file: file, access: a, handler: h}, nil
}
func (h *sftpFiles) Filewrite(r *sftp.Request) (io.WriterAt, error)          { return h.openWrite(r) }
func (h *sftpFiles) OpenFile(r *sftp.Request) (sftp.WriterAtReaderAt, error) { return h.openWrite(r) }
func (h *sftpFiles) openWrite(r *sftp.Request) (*sftpHandle, error) {
	a, rel, err := h.resolve(r.Context(), r.Filepath, true)
	if err != nil {
		return nil, err
	}
	file, err := a.sftpWrite(rel, r.Pflags())
	if err != nil {
		a.close()
		return nil, sftpError(err)
	}
	return &sftpHandle{file: file, access: a, handler: h, append: r.Pflags().Append}, nil
}
func (a *access) sftpWrite(relative string, flags sftp.FileOpenFlags) (*os.File, error) {
	if relative == "" {
		return nil, storage.Failed("file_invalid_path")
	}
	parent, name, err := a.parent(relative)
	if err != nil {
		return nil, err
	}
	defer unix.Close(parent)
	source, err := openUnder(parent, name, unix.O_PATH)
	var fd int
	if storage.ErrorCode(err) == "file_not_found" && flags.Creat {
		fd, err = unix.Openat(parent, name, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
		if err != nil {
			return nil, fileError(err)
		}
		if unix.Fchown(fd, 0, a.gid) != nil || unix.Fchmod(fd, 0660) != nil {
			unix.Close(fd)
			return nil, storage.Failed("file_unsafe")
		}
	} else {
		if err != nil {
			return nil, err
		}
		defer unix.Close(source)
		if flags.Creat && flags.Excl {
			return nil, storage.Failed("file_exists")
		}
		var st unix.Stat_t
		if unix.Fstat(source, &st) != nil || entryKind(st) != "file" {
			return nil, storage.Failed("file_unsafe")
		}
		mode := unix.O_RDWR | unix.O_CLOEXEC | unix.O_NONBLOCK
		if flags.Append {
			mode |= unix.O_APPEND
		}
		fd, err = unix.Open("/proc/self/fd/"+strconv.Itoa(source), mode, 0)
		if err != nil {
			return nil, fileError(err)
		}
	}
	if flags.Trunc {
		if err = unix.Ftruncate(fd, 0); err != nil {
			unix.Close(fd)
			return nil, fileError(err)
		}
	}
	if flags.Append {
		_, _ = unix.Seek(fd, 0, io.SeekEnd)
	}
	return os.NewFile(uintptr(fd), name), nil
}

type sftpDirInfo struct{ name string }

func (d sftpDirInfo) Name() string       { return d.name }
func (d sftpDirInfo) Size() int64        { return 0 }
func (d sftpDirInfo) Mode() os.FileMode  { return os.ModeDir | 0750 }
func (d sftpDirInfo) ModTime() time.Time { return time.Time{} }
func (d sftpDirInfo) IsDir() bool        { return true }
func (d sftpDirInfo) Sys() any           { return nil }

type infoList []os.FileInfo

func (l infoList) ListAt(dest []os.FileInfo, offset int64) (int, error) {
	if offset >= int64(len(l)) {
		return 0, io.EOF
	}
	n := copy(dest, l[offset:])
	if int(offset)+n == len(l) {
		return n, io.EOF
	}
	return n, nil
}
func (h *sftpFiles) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	if r.Method == "Readlink" {
		return nil, sftp.ErrSSHFxOpUnsupported
	}
	if r.Filepath == "/" || r.Filepath == "." {
		if r.Method == "Stat" || r.Method == "Lstat" {
			return infoList{sftpDirInfo{"/"}}, nil
		}
		result := infoList{}
		for _, item := range h.manager.shares.SharesForService(r.Context(), h.identity, "sftp") {
			if h.allowed(item.Share.ID, false) {
				result = append(result, sftpDirInfo{item.Share.Name})
			}
		}
		return result, nil
	}
	a, relative, err := h.resolve(r.Context(), r.Filepath, false)
	if err != nil {
		return nil, err
	}
	defer a.close()
	flag := unix.O_PATH
	if r.Method == "List" {
		flag = unix.O_RDONLY | unix.O_DIRECTORY
	}
	fd, err := openUnder(a.root, relative, flag)
	if err != nil {
		return nil, sftpError(err)
	}
	file := os.NewFile(uintptr(fd), path.Base(r.Filepath))
	defer file.Close()
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || entryKind(st) == "blocked" {
		return nil, sftp.ErrSSHFxPermissionDenied
	}
	if r.Method != "List" {
		info, err := file.Stat()
		return infoList{info}, err
	}
	result := infoList{}
	for {
		entries, err := file.ReadDir(128)
		for _, entry := range entries {
			if relative == "" && entry.Name() == ".recycle" || !ValidName(entry.Name()) {
				continue
			}
			child, e := openUnder(fd, entry.Name(), unix.O_PATH)
			if e != nil {
				continue
			}
			var st unix.Stat_t
			if unix.Fstat(child, &st) == nil && entryKind(st) != "blocked" {
				childFile := os.NewFile(uintptr(child), entry.Name())
				info, e := childFile.Stat()
				childFile.Close()
				if e == nil {
					result = append(result, info)
				}
			} else {
				unix.Close(child)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, sftp.ErrSSHFxFailure
		}
	}
	return result, nil
}
func (h *sftpFiles) Filecmd(r *sftp.Request) error {
	a, relative, err := h.resolve(r.Context(), r.Filepath, true)
	if err != nil {
		return err
	}
	defer a.close()
	if relative == "" {
		return sftp.ErrSSHFxPermissionDenied
	}
	switch r.Method {
	case "Mkdir":
		return sftpError(a.perform(Action{Action: "mkdir", Path: relative}))
	case "Rename":
		target, dest, err := h.resolve(r.Context(), r.Target, true)
		if err != nil {
			return err
		}
		defer target.close()
		if dest == "" || a.share.VolumeID != target.share.VolumeID {
			return sftp.ErrSSHFxPermissionDenied
		}
		return sftpError(a.moveTo(Action{Path: relative, Destination: dest}, target))
	case "Remove", "Rmdir":
		fd, err := openUnder(a.root, relative, unix.O_PATH)
		if err != nil {
			return sftpError(err)
		}
		var st unix.Stat_t
		statErr := unix.Fstat(fd, &st)
		unix.Close(fd)
		if statErr != nil || entryKind(st) == "blocked" || (r.Method == "Remove" && entryKind(st) != "file") || (r.Method == "Rmdir" && entryKind(st) != "directory") {
			return sftp.ErrSSHFxPermissionDenied
		}
		if r.Method == "Rmdir" {
			dir, err := openUnder(a.root, relative, unix.O_RDONLY|unix.O_DIRECTORY)
			if err != nil {
				return sftpError(err)
			}
			file := os.NewFile(uintptr(dir), "dir")
			entries, err := file.ReadDir(1)
			file.Close()
			if err != io.EOF || len(entries) != 0 {
				return sftp.ErrSSHFxFailure
			}
		}
		return sftpError(a.perform(Action{Action: "delete", Path: relative}))
	case "Setstat":
		attrs := r.AttrFlags()
		if attrs.UidGid || attrs.Permissions {
			return sftp.ErrSSHFxOpUnsupported
		}
		if !attrs.Size && !attrs.Acmodtime {
			return nil
		}
		file, err := a.sftpWrite(relative, sftp.FileOpenFlags{Write: true})
		if err != nil {
			return sftpError(err)
		}
		defer file.Close()
		if attrs.Size {
			if r.Attributes().Size > 1<<63-1 {
				return sftp.ErrSSHFxFailure
			}
			if err = file.Truncate(int64(r.Attributes().Size)); err != nil {
				return sftp.ErrSSHFxFailure
			}
		}
		if attrs.Acmodtime {
			if err = unix.Futimes(int(file.Fd()), []unix.Timeval{unix.NsecToTimeval(r.Attributes().AccessTime().UnixNano()), unix.NsecToTimeval(r.Attributes().ModTime().UnixNano())}); err != nil {
				return sftp.ErrSSHFxFailure
			}
		}
		return nil
	default:
		return sftp.ErrSSHFxOpUnsupported
	}
}
