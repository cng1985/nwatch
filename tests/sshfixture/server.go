// Package sshfixture 提供测试用的 SSH/SFTP 服务，只在测试里启动。
package sshfixture

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strconv"
	"strings"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// Options 决定测试服务接受哪种登录。
type Options struct {
	Addr       string
	User       string
	Password   string
	Authorized map[string]bool
}

// Server 是一个只监听本机的测试 SSH 服务。
type Server struct {
	Addr        string
	Port        int
	Fingerprint string
	ln          net.Listener
}

// Start 在本机启动测试服务。Addr 为空时使用 127.0.0.1:0。
func Start(opts Options) (*Server, error) {
	if opts.Addr == "" {
		opts.Addr = "127.0.0.1:0"
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		return nil, err
	}
	config := &ssh.ServerConfig{}
	config.AddHostKey(signer)
	if opts.Password != "" {
		config.PasswordCallback = func(meta ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if meta.User() != opts.User || !sameSecret(pass, []byte(opts.Password)) {
				return nil, fmt.Errorf("denied")
			}
			return &ssh.Permissions{}, nil
		}
	}
	if len(opts.Authorized) > 0 {
		config.PublicKeyCallback = func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if meta.User() != opts.User || !opts.Authorized[ssh.FingerprintSHA256(key)] {
				return nil, fmt.Errorf("denied")
			}
			return &ssh.Permissions{}, nil
		}
	}
	ln, err := net.Listen("tcp", opts.Addr)
	if err != nil {
		return nil, err
	}
	host, portText, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		ln.Close()
		return nil, err
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		ln.Close()
		return nil, err
	}
	server := &Server{
		Addr:        net.JoinHostPort(host, portText),
		Port:        port,
		Fingerprint: ssh.FingerprintSHA256(signer.PublicKey()),
		ln:          ln,
	}
	go server.accept(config)
	return server, nil
}

// Close 停止监听。已经打开的连接会随后失败。
func (s *Server) Close() {
	if s != nil && s.ln != nil {
		_ = s.ln.Close()
	}
}

func (s *Server) accept(config *ssh.ServerConfig) {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go handleConn(conn, config)
	}
}

func handleConn(conn net.Conn, config *ssh.ServerConfig) {
	sshConn, chans, reqs, err := ssh.NewServerConn(conn, config)
	if err != nil {
		_ = conn.Close()
		return
	}
	defer sshConn.Close()
	go ssh.DiscardRequests(reqs)
	for ch := range chans {
		if ch.ChannelType() != "session" {
			_ = ch.Reject(ssh.UnknownChannelType, "unsupported")
			continue
		}
		channel, requests, err := ch.Accept()
		if err != nil {
			continue
		}
		go handleSession(channel, requests)
	}
}

func handleSession(channel ssh.Channel, requests <-chan *ssh.Request) {
	defer channel.Close()
	for req := range requests {
		switch req.Type {
		case "pty-req", "window-change", "env":
			_ = req.Reply(true, nil)
		case "shell":
			_ = req.Reply(true, nil)
			go echoShell(channel)
		case "exec":
			cmd := payloadString(req.Payload)
			_ = req.Reply(cmd != "", nil)
			if strings.HasPrefix(cmd, "export NWATCH_SID=") {
				go echoShell(channel)
				continue
			}
			if cmd != "" {
				go runExec(channel, cmd)
			}
		case "subsystem":
			if subsystemName(req.Payload) == "sftp" {
				_ = req.Reply(true, nil)
				server, err := sftp.NewServer(channel)
				if err != nil {
					return
				}
				_ = server.Serve()
				return
			}
			_ = req.Reply(false, nil)
		default:
			_ = req.Reply(false, nil)
		}
	}
}

func echoShell(channel ssh.Channel) {
	_, _ = io.WriteString(channel, "nwatch-ssh-fixture\r\n")
	buf := make([]byte, 1024)
	for {
		n, err := channel.Read(buf)
		if n > 0 {
			_, _ = channel.Write(buf[:n])
		}
		if err != nil {
			return
		}
	}
}

func runExec(channel ssh.Channel, cmd string) {
	out, err := exec.Command("sh", "-c", cmd).CombinedOutput()
	if len(out) > 0 {
		_, _ = channel.Write(out)
	}
	if err != nil && len(out) == 0 {
		_, _ = io.WriteString(channel, err.Error())
	}
	status := make([]byte, 4)
	if err != nil {
		status[3] = 1
	}
	_, _ = channel.SendRequest("exit-status", false, status)
	_ = channel.Close()
}

func payloadString(payload []byte) string { return subsystemName(payload) }

func subsystemName(payload []byte) string {
	if len(payload) < 4 {
		return ""
	}
	n := int(binary.BigEndian.Uint32(payload[:4]))
	if n < 0 || 4+n > len(payload) {
		return ""
	}
	return string(payload[4 : 4+n])
}

func sameSecret(got, want []byte) bool {
	if len(got) != len(want) {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}
