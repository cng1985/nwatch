package download

import (
	"context"
	"crypto/tls"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jlaffaye/ftp"
)

func fetchFTP(ctx context.Context, rawURL, partPath string, max int64, onBytes func(done, total int64)) (string, int64, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" {
		return "", 0, errBadURL
	}
	remote := parsed.Path
	if remote == "" || remote == "/" {
		return "", 0, errBadURL
	}
	addr := parsed.Host
	if parsed.Port() == "" {
		addr += ":21"
	}
	opts := []ftp.DialOption{ftp.DialWithTimeout(20 * time.Second), ftp.DialWithContext(ctx)}
	if strings.EqualFold(parsed.Scheme, SchemeFTPS) {
		tlsConfig := &tls.Config{ServerName: parsed.Hostname(), MinVersion: tls.VersionTLS12}
		if parsed.Port() == "990" {
			opts = append(opts, ftp.DialWithTLS(tlsConfig))
		} else {
			opts = append(opts, ftp.DialWithExplicitTLS(tlsConfig))
		}
	}
	conn, err := ftp.Dial(addr, opts...)
	if err != nil {
		return "", 0, err
	}
	defer conn.Quit()
	user, pass := "anonymous", "nwatch@"
	if parsed.User != nil {
		user = parsed.User.Username()
		if secret, ok := parsed.User.Password(); ok && secret != "" {
			pass = secret
		}
	}
	if err := conn.Login(user, pass); err != nil {
		return "", 0, err
	}
	var total int64
	if size, err := conn.FileSize(remote); err == nil && size >= 0 {
		total = size
	}
	var offset int64
	if info, err := os.Stat(partPath); err == nil {
		offset = info.Size()
	}
	body, err := conn.RetrFrom(remote, uint64(offset))
	if err != nil && offset > 0 {
		offset = 0
		body, err = conn.Retr(remote)
	}
	if err != nil {
		return "", 0, err
	}
	if err := os.MkdirAll(dirOf(partPath), 0o755); err != nil {
		body.Close()
		return "", 0, err
	}
	flags := os.O_CREATE | os.O_WRONLY
	if offset > 0 {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	file, err := os.OpenFile(partPath, flags, 0o644)
	if err != nil {
		body.Close()
		return "", 0, err
	}
	defer file.Close()
	if onBytes != nil {
		onBytes(offset, total)
	}
	done, err := copyProgress(ctx, file, body, offset, max, func(n int64) {
		if onBytes != nil {
			onBytes(n, total)
		}
	})
	name := safeFileName(remote)
	if name == "download" {
		name = "download.bin"
	}
	return name, done, err
}
