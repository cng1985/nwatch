package remote

import (
	"crypto/rand"
	"encoding/hex"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// Options 是远程会话的运行参数。
type Options struct {
	Enabled     bool
	IdleTimeout time.Duration
	MaxLifetime time.Duration
	MaxSessions int
	MaxUpload   int64
	TicketTTL   time.Duration
}

type issued struct {
	sessionID string
	exp       time.Time
}

type live struct {
	id      string
	hostID  uint
	owner   string
	client  *ssh.Client
	sftp    *sftp.Client
	home    string
	created time.Time
	touch   time.Time
	shellOn bool
	closed  bool
	mu      sync.Mutex
}

// Hub 管理已经打开的 SSH 会话。
type Hub struct {
	opts     Options
	repo     *Repository
	secret   []byte
	mu       sync.Mutex
	sessions map[string]*live
	tickets  map[string]issued
	stop     chan struct{}
	once     sync.Once
}

func NewHub(opts Options, repo *Repository, secret []byte) *Hub {
	if opts.IdleTimeout <= 0 {
		opts.IdleTimeout = 15 * time.Minute
	}
	if opts.MaxLifetime <= 0 {
		opts.MaxLifetime = 4 * time.Hour
	}
	if opts.MaxSessions <= 0 {
		opts.MaxSessions = 8
	}
	if opts.MaxUpload <= 0 {
		opts.MaxUpload = 256 << 20
	}
	if opts.TicketTTL <= 0 {
		opts.TicketTTL = 30 * time.Second
	}
	h := &Hub{
		opts:     opts,
		repo:     repo,
		secret:   append([]byte(nil), secret...),
		sessions: map[string]*live{},
		tickets:  map[string]issued{},
		stop:     make(chan struct{}),
	}
	go h.sweep()
	return h
}

func (h *Hub) Enabled() bool { return h != nil && h.opts.Enabled }

func (h *Hub) Close() {
	if h == nil {
		return
	}
	h.once.Do(func() {
		close(h.stop)
		h.mu.Lock()
		all := h.sessions
		h.sessions = map[string]*live{}
		h.tickets = map[string]issued{}
		h.mu.Unlock()
		for _, item := range all {
			item.close()
		}
	})
}

func (h *Hub) sweep() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-h.stop:
			return
		case <-ticker.C:
			h.expire()
		}
	}
}

func (h *Hub) expire() {
	now := time.Now()
	h.mu.Lock()
	var drop []*live
	for id, item := range h.sessions {
		item.mu.Lock()
		idle := now.Sub(item.touch) > h.opts.IdleTimeout
		life := now.Sub(item.created) > h.opts.MaxLifetime
		item.mu.Unlock()
		if idle || life {
			delete(h.sessions, id)
			drop = append(drop, item)
		}
	}
	for id, item := range h.tickets {
		if now.After(item.exp) {
			delete(h.tickets, id)
		}
	}
	h.mu.Unlock()
	for _, item := range drop {
		slog.Info("远程会话已超时", "session", item.id)
		item.close()
	}
}

func (h *Hub) DropHost(id uint) {
	h.mu.Lock()
	var drop []*live
	for sid, item := range h.sessions {
		if item.hostID == id {
			delete(h.sessions, sid)
			drop = append(drop, item)
		}
	}
	h.mu.Unlock()
	for _, item := range drop {
		item.close()
	}
}

func (h *Hub) open(client *ssh.Client, fs *sftp.Client, home string, host Host, owner string) (string, string, error) {
	if !h.opts.Enabled {
		closeClient(client, fs)
		return "", "", ErrDisabled
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.sessions) >= h.opts.MaxSessions {
		closeClient(client, fs)
		return "", "", ErrBusy
	}
	now := time.Now()
	item := &live{
		id:      newID(),
		hostID:  host.ID,
		owner:   owner,
		client:  client,
		sftp:    fs,
		home:    home,
		created: now,
		touch:   now,
	}
	h.sessions[item.id] = item
	slog.Info("远程会话已打开", "user", owner, "host", host.Address, "session", item.id)
	return item.id, h.issueLocked(item.id), nil
}

func (h *Hub) Get(id string) (*live, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	item := h.sessions[id]
	if item == nil {
		return nil, ErrNotFound
	}
	return item, nil
}

func (h *Hub) CloseSession(id string) error {
	h.mu.Lock()
	item := h.sessions[id]
	delete(h.sessions, id)
	h.mu.Unlock()
	if item == nil {
		return ErrNotFound
	}
	slog.Info("远程会话已关闭", "session", id, "user", item.owner)
	item.close()
	return nil
}

func (h *Hub) Issue(id string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sessions[id] == nil {
		return "", ErrNotFound
	}
	return h.issueLocked(id), nil
}

func (h *Hub) issueLocked(sessionID string) string {
	now := time.Now()
	for id, item := range h.tickets {
		if now.After(item.exp) {
			delete(h.tickets, id)
		}
	}
	token := newID()
	h.tickets[token] = issued{sessionID: sessionID, exp: now.Add(h.opts.TicketTTL)}
	return token
}

func (h *Hub) Redeem(token string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	item, ok := h.tickets[token]
	if !ok || time.Now().After(item.exp) {
		delete(h.tickets, token)
		return "", ErrNotFound
	}
	delete(h.tickets, token)
	if h.sessions[item.sessionID] == nil {
		return "", ErrNotFound
	}
	return item.sessionID, nil
}

func (s *live) Touch() {
	s.mu.Lock()
	s.touch = time.Now()
	s.mu.Unlock()
}

func (s *live) SFTP() (*sftp.Client, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, "", ErrNotFound
	}
	s.touch = time.Now()
	if s.sftp == nil {
		return nil, s.home, ErrNoSFTP
	}
	return s.sftp, s.home, nil
}

func (s *live) markShell(on bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	if on && s.shellOn {
		return false
	}
	s.shellOn = on
	s.touch = time.Now()
	return true
}

func (s *live) startShell(cols, rows int) (io.WriteCloser, io.Reader, *ssh.Session, error) {
	if !s.markShell(true) {
		return nil, nil, nil, ErrShellBusy
	}
	s.mu.Lock()
	client := s.client
	closed := s.closed
	s.mu.Unlock()
	fail := func(err error) (io.WriteCloser, io.Reader, *ssh.Session, error) {
		s.markShell(false)
		return nil, nil, nil, err
	}
	if closed || client == nil {
		return fail(ErrNotFound)
	}
	sess, err := client.NewSession()
	if err != nil {
		return fail(err)
	}
	if err := requestPty(sess, rows, cols); err != nil {
		_ = sess.Close()
		return fail(err)
	}
	stdin, stdout, err := sessionPipes(sess)
	if err != nil {
		_ = sess.Close()
		return fail(err)
	}
	if err := sess.Start(shellCommand(s.id)); err != nil {
		_ = sess.Close()
		sess, err = client.NewSession()
		if err != nil {
			return fail(err)
		}
		if err := requestPty(sess, rows, cols); err != nil {
			_ = sess.Close()
			return fail(err)
		}
		stdin, stdout, err = sessionPipes(sess)
		if err != nil {
			_ = sess.Close()
			return fail(err)
		}
		if err := sess.Shell(); err != nil {
			_ = sess.Close()
			return fail(err)
		}
	}
	return stdin, stdout, sess, nil
}

func requestPty(sess *ssh.Session, rows, cols int) error {
	return sess.RequestPty("xterm-256color", rows, cols, ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	})
}

func sessionPipes(sess *ssh.Session) (io.WriteCloser, io.Reader, error) {
	stdin, err := sess.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	return stdin, stdout, nil
}

func shellCommand(id string) string {
	return "export NWATCH_SID=" + id + "; exec \"${SHELL:-/bin/bash}\" -l"
}

func (s *live) close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	client := s.client
	fs := s.sftp
	s.client = nil
	s.sftp = nil
	s.mu.Unlock()
	closeClient(client, fs)
}

func closeClient(client *ssh.Client, fs *sftp.Client) {
	if fs != nil {
		_ = fs.Close()
	}
	if client != nil {
		_ = client.Close()
	}
}

func newID() string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func clampSize(cols, rows int) (int, int) {
	if cols < 20 {
		cols = 80
	} else if cols > 500 {
		cols = 500
	}
	if rows < 5 {
		rows = 24
	} else if rows > 200 {
		rows = 200
	}
	return cols, rows
}
