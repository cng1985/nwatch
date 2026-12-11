package download

import (
	"net/url"
	"strings"
	"unicode"
)

func classify(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 8192 || strings.ContainsRune(raw, 0) {
		return "", errBadURL
	}
	if strings.HasPrefix(strings.ToLower(raw), "magnet:?") {
		if !strings.Contains(strings.ToLower(raw), "xt=urn:btih:") {
			return "", errBadURL
		}
		return SchemeMagnet, nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return "", errBadURL
	}
	switch strings.ToLower(parsed.Scheme) {
	case SchemeHTTP, SchemeHTTPS, SchemeFTP, SchemeFTPS:
		return strings.ToLower(parsed.Scheme), nil
	default:
		return "", errBadURL
	}
}

func redactSource(raw, scheme string) string {
	if scheme == SchemeFile {
		return "本地种子文件"
	}
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.User == nil {
		return raw
	}
	parsed.User = url.User(parsed.User.Username())
	return parsed.String()
}

func safeFileName(name string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	var b strings.Builder
	for _, r := range name {
		if r < 0x20 || r == '/' || r == '\\' || unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	name = strings.Trim(b.String(), ". ")
	if name == "" || name == "." || name == ".." {
		return "download"
	}
	runes := []rune(name)
	if len(runes) > 160 {
		name = string(runes[:160])
	}
	return name
}

func nameFromURL(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	base := safeFileName(parsed.Path)
	if base == "download" {
		return ""
	}
	return base
}
