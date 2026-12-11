package download

import (
	"context"
	"errors"
	"mime"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

func fetchHTTP(ctx context.Context, rawURL, partPath string, max int64, onBytes func(done, total int64)) (string, int64, error) {
	var offset int64
	if info, err := os.Stat(partPath); err == nil {
		offset = info.Size()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", 0, errBadURL
	}
	if offset > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-")
	}
	req.Header.Set("User-Agent", "nwatch-download")
	client := &http.Client{
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   20 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			ResponseHeaderTimeout: 30 * time.Second,
			TLSHandshakeTimeout:   15 * time.Second,
			IdleConnTimeout:       30 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("重定向过多")
			}
			if req.URL.Scheme != SchemeHTTP && req.URL.Scheme != SchemeHTTPS {
				return errBadURL
			}
			return nil
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		return headerName(resp.Header, rawURL), offset, nil
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return "", 0, errors.New("服务器返回 " + resp.Status)
	}
	flags := os.O_CREATE | os.O_WRONLY
	start := int64(0)
	if resp.StatusCode == http.StatusPartialContent && offset > 0 {
		flags |= os.O_APPEND
		start = offset
	} else {
		flags |= os.O_TRUNC
		offset = 0
		start = 0
	}
	if err := os.MkdirAll(dirOf(partPath), 0o755); err != nil {
		return "", 0, err
	}
	file, err := os.OpenFile(partPath, flags, 0o644)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	var total int64
	if resp.ContentLength >= 0 {
		total = start + resp.ContentLength
	}
	if onBytes != nil {
		onBytes(start, total)
	}
	done, err := copyProgress(ctx, file, resp.Body, start, max, func(n int64) {
		if onBytes != nil {
			onBytes(n, total)
		}
	})
	if err != nil {
		return headerName(resp.Header, rawURL), done, err
	}
	return headerName(resp.Header, rawURL), done, nil
}

func headerName(header http.Header, rawURL string) string {
	if name := dispositionName(header.Get("Content-Disposition")); name != "" {
		return safeFileName(name)
	}
	if name := nameFromURL(rawURL); name != "" {
		return name
	}
	return "download"
}

func dispositionName(value string) string {
	if value == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(value)
	if err != nil {
		return ""
	}
	return params["filename"]
}

func dirOf(path string) string {
	i := strings.LastIndexAny(path, `/\`)
	if i <= 0 {
		return "."
	}
	return path[:i]
}
