package remote

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type dialOutcome struct {
	client      *ssh.Client
	fingerprint string
	keyType     string
	changed     bool
}

func dialSSH(user, address string, port int, auth []ssh.AuthMethod, known string, accept bool) (dialOutcome, error) {
	var out dialOutcome
	if len(auth) == 0 {
		return out, errors.New("缺少登录凭据")
	}
	known = strings.TrimSpace(known)
	config := &ssh.ClientConfig{
		User: user,
		Auth: auth,
		HostKeyCallback: func(hostname string, remote net.Addr, key ssh.PublicKey) error {
			out.fingerprint = ssh.FingerprintSHA256(key)
			out.keyType = key.Type()
			if known != "" && known != out.fingerprint {
				out.changed = true
			}
			if known == out.fingerprint {
				return nil
			}
			if accept {
				return nil
			}
			return ErrNeedConfirm
		},
		Timeout: 12 * time.Second,
	}
	client, err := ssh.Dial("tcp", net.JoinHostPort(address, fmt.Sprintf("%d", port)), config)
	if err != nil {
		return out, err
	}
	out.client = client
	return out, nil
}

func parsePrivate(pemText, passphrase string) (privatePEM string, public string, fingerprint string, keyType string, err error) {
	raw, err := ssh.ParseRawPrivateKey([]byte(pemText))
	if err != nil {
		if strings.TrimSpace(passphrase) == "" {
			return "", "", "", "", err
		}
		raw, err = ssh.ParseRawPrivateKeyWithPassphrase([]byte(pemText), []byte(passphrase))
		if err != nil {
			return "", "", "", "", err
		}
	}
	return materialize(raw, "")
}

func generatePrivate(kind, comment string) (privatePEM string, public string, fingerprint string, keyType string, err error) {
	var raw any
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "rsa":
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return "", "", "", "", err
		}
		raw = key
	default:
		_, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return "", "", "", "", err
		}
		raw = key
	}
	return materialize(raw, comment)
}

func materialize(raw any, comment string) (privatePEM string, public string, fingerprint string, keyType string, err error) {
	block, err := ssh.MarshalPrivateKey(raw.(crypto.PrivateKey), comment)
	if err != nil {
		return "", "", "", "", err
	}
	signer, err := ssh.NewSignerFromKey(raw)
	if err != nil {
		return "", "", "", "", err
	}
	return string(pem.EncodeToMemory(block)), string(ssh.MarshalAuthorizedKey(signer.PublicKey())), ssh.FingerprintSHA256(signer.PublicKey()), signer.PublicKey().Type(), nil
}

func signerFromPEM(pemText string) (ssh.Signer, error) {
	raw, err := ssh.ParseRawPrivateKey([]byte(pemText))
	if err != nil {
		return nil, err
	}
	return ssh.NewSignerFromKey(raw)
}
