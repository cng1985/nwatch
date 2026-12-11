package remote

import (
	"archive/zip"
	"io"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/cng1985/nwatch/internal/modules/ops/files"
	"github.com/pkg/sftp"
)

const (
	maxListEntries = 5000
	maxBatchPaths  = 200
	maxZipFiles    = 20000
	maxPreviewCopy = 8 << 20
	maxRawBytes    = 32 << 20
)

func (h *Hub) Places(id string) (files.PlacesResult, error) {
	if !h.opts.Enabled {
		return files.PlacesResult{Enabled: false, Places: []files.Place{}, Drives: []files.Place{}, Reason: ErrDisabled.Error()}, nil
	}
	sess, err := h.Get(id)
	if err != nil {
		return files.PlacesResult{}, err
	}
	client, home, err := sess.SFTP()
	if err != nil {
		return files.PlacesResult{Enabled: false, Places: []files.Place{}, Drives: []files.Place{}, Reason: err.Error()}, nil
	}
	if home == "" {
		home = "/"
	}
	places := []files.Place{
		{ID: "computer", Name: "此电脑", Path: "", Kind: "computer"},
		{ID: "home", Name: "主目录", Path: home, Kind: "home"},
		{ID: "root", Name: "根目录", Path: "/", Kind: "drive"},
	}
	for _, item := range []struct{ id, name, sub string }{
		{"desktop", "桌面", "Desktop"},
		{"documents", "文档", "Documents"},
		{"downloads", "下载", "Downloads"},
	} {
		full := path.Join(home, item.sub)
		info, statErr := client.Stat(full)
		if statErr == nil && info.IsDir() {
			places = append(places, files.Place{ID: item.id, Name: item.name, Path: full, Kind: item.id})
		}
	}
	return files.PlacesResult{
		Enabled:   true,
		Separator: "/",
		Home:      home,
		MaxUpload: h.opts.MaxUpload,
		Places:    places,
		Drives:    []files.Place{{ID: "drive", Name: "根目录", Path: "/", Kind: "drive"}},
	}, nil
}

func (h *Hub) List(id, raw string, hidden bool) (files.ListResult, error) {
	client, _, err := h.client(id)
	if err != nil {
		return files.ListResult{}, err
	}
	cleaned, err := cleanRemote(raw)
	if err != nil {
		return files.ListResult{}, err
	}
	if cleaned == "" {
		return files.ListResult{
			Enabled:  true,
			Name:     "此电脑",
			Computer: true,
			Crumbs:   remoteCrumbs(""),
			Items: []files.Entry{{
				Name: "根目录",
				Path: "/",
				Dir:  true,
				Kind: "drive",
			}},
		}, nil
	}
	info, err := client.Stat(cleaned)
	if err != nil {
		return files.ListResult{}, err
	}
	if !info.IsDir() {
		return files.ListResult{}, ErrBadPath
	}
	rows, err := client.ReadDir(cleaned)
	if err != nil {
		return files.ListResult{}, err
	}
	items := make([]files.Entry, 0, len(rows))
	for _, row := range rows {
		entry := remoteEntry(client, cleaned, row)
		if files.IsPartName(entry.Name) || (entry.Hidden && !hidden) {
			continue
		}
		items = append(items, entry)
	}
	slices.SortFunc(items, func(a, b files.Entry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	truncated := false
	if len(items) > maxListEntries {
		items = items[:maxListEntries]
		truncated = true
	}
	return files.ListResult{
		Enabled:   true,
		Path:      cleaned,
		Parent:    remoteParent(cleaned),
		Name:      remoteName(cleaned),
		Truncated: truncated,
		Crumbs:    remoteCrumbs(cleaned),
		Items:     items,
	}, nil
}

func (h *Hub) Mkdir(id, parent, name string) (files.Entry, error) {
	client, _, err := h.client(id)
	if err != nil {
		return files.Entry{}, err
	}
	dir, err := cleanRemote(parent)
	if err != nil || dir == "" {
		return files.Entry{}, ErrBadPath
	}
	if err := validRemoteName(name); err != nil {
		return files.Entry{}, err
	}
	dest := path.Join(dir, name)
	if !withinRemote(dir, dest) {
		return files.Entry{}, ErrBadPath
	}
	if _, err := client.Stat(dest); err == nil {
		return files.Entry{}, ErrExists
	}
	if err := client.Mkdir(dest); err != nil {
		return files.Entry{}, err
	}
	return remoteStat(client, dest)
}

func (h *Hub) Rename(id, raw, name string) (files.Entry, error) {
	client, _, err := h.client(id)
	if err != nil {
		return files.Entry{}, err
	}
	full, err := cleanRemote(raw)
	if err != nil || full == "" || full == "/" {
		return files.Entry{}, ErrBadPath
	}
	if err := validRemoteName(name); err != nil {
		return files.Entry{}, err
	}
	dest := path.Join(path.Dir(full), name)
	if !withinRemote(path.Dir(full), dest) {
		return files.Entry{}, ErrBadPath
	}
	if full == dest {
		return remoteStat(client, full)
	}
	if _, err := client.Stat(dest); err == nil {
		return files.Entry{}, ErrExists
	}
	if err := client.Rename(full, dest); err != nil {
		return files.Entry{}, err
	}
	return remoteStat(client, dest)
}

func (h *Hub) Delete(id string, paths []string) (files.DeleteResult, error) {
	client, _, err := h.client(id)
	if err != nil {
		return files.DeleteResult{}, err
	}
	if len(paths) == 0 || len(paths) > maxBatchPaths {
		return files.DeleteResult{}, ErrBadPath
	}
	result := files.DeleteResult{}
	for _, raw := range paths {
		full, err := cleanRemote(raw)
		if err != nil || full == "" || full == "/" {
			result.Failed = append(result.Failed, files.DeleteFailure{Path: raw, Error: ErrProtected.Error()})
			continue
		}
		if err := client.RemoveAll(full); err != nil {
			result.Failed = append(result.Failed, files.DeleteFailure{Path: full, Error: "删除失败"})
			continue
		}
		result.Deleted++
	}
	return result, nil
}

func (h *Hub) SaveUpload(id, dir, name string, body io.Reader) (int64, error) {
	client, _, err := h.client(id)
	if err != nil {
		return 0, err
	}
	parent, err := cleanRemote(dir)
	if err != nil || parent == "" {
		return 0, ErrBadPath
	}
	rel, err := safeRelative(name)
	if err != nil {
		return 0, err
	}
	dest := path.Join(parent, rel)
	if !withinRemote(parent, dest) {
		return 0, ErrBadPath
	}
	nested := path.Dir(dest)
	if nested != parent {
		if err := client.MkdirAll(nested); err != nil {
			return 0, err
		}
	}
	file, err := client.Create(dest)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	n, err := io.Copy(file, io.LimitReader(body, h.opts.MaxUpload+1))
	if err != nil {
		return n, err
	}
	if n > h.opts.MaxUpload {
		_ = file.Close()
		_ = client.Remove(dest)
		return n, ErrTooLarge
	}
	return n, nil
}

func (h *Hub) Open(id, raw string) (*sftp.File, os.FileInfo, error) {
	client, _, err := h.client(id)
	if err != nil {
		return nil, nil, err
	}
	full, err := cleanRemote(raw)
	if err != nil || full == "" {
		return nil, nil, ErrBadPath
	}
	info, err := client.Stat(full)
	if err != nil {
		return nil, nil, err
	}
	if info.IsDir() {
		return nil, nil, ErrIsDir
	}
	file, err := client.Open(full)
	if err != nil {
		return nil, nil, err
	}
	return file, info, nil
}

func (h *Hub) Preview(id, raw string) (files.Preview, error) {
	client, _, err := h.client(id)
	if err != nil {
		return files.Preview{}, err
	}
	full, err := cleanRemote(raw)
	if err != nil || full == "" {
		return files.Preview{}, ErrBadPath
	}
	info, err := client.Stat(full)
	if err != nil {
		return files.Preview{}, err
	}
	if info.IsDir() {
		return files.Preview{}, ErrBadPath
	}
	view := files.Preview{
		Name: info.Name(),
		Path: full,
		Kind: files.KindOf(info.Name()),
		Mime: files.MimeOf(info.Name()),
		Size: info.Size(),
		Ext:  strings.ToLower(path.Ext(info.Name())),
	}
	switch view.Kind {
	case "image", "pdf":
		if info.Size() > maxRawBytes {
			view.Message = "文件过大，请下载后查看"
		}
		return view, nil
	case "legacy-office":
		view.Kind = "unsupported"
		view.Message = "旧版 Office 文档请下载后用本地程序打开"
		return view, nil
	}
	if info.Size() > maxPreviewCopy {
		if view.Kind != "text" && view.Kind != "csv" && view.Kind != "document" && view.Kind != "sheet" && view.Kind != "slides" {
			view.Kind = "unsupported"
		}
		view.Message = "文件过大，请下载后查看"
		return view, nil
	}
	file, err := client.Open(full)
	if err != nil {
		return files.Preview{}, err
	}
	defer file.Close()
	tmp, err := os.CreateTemp("", "nwatch-remote-*"+path.Ext(info.Name()))
	if err != nil {
		return files.Preview{}, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := io.Copy(tmp, io.LimitReader(file, maxPreviewCopy+1)); err != nil {
		tmp.Close()
		return files.Preview{}, err
	}
	if err := tmp.Close(); err != nil {
		return files.Preview{}, err
	}
	inspected, err := files.InspectFile(tmpName)
	if err != nil {
		return files.Preview{}, err
	}
	inspected.Name = info.Name()
	inspected.Path = full
	return inspected, nil
}

func (h *Hub) WriteZip(id string, paths []string, w io.Writer) error {
	client, _, err := h.client(id)
	if err != nil {
		return err
	}
	if len(paths) == 0 || len(paths) > maxBatchPaths {
		return ErrBadPath
	}
	cleaned := make([]string, 0, len(paths))
	for _, raw := range paths {
		full, err := cleanRemote(raw)
		if err != nil || full == "" {
			return ErrBadPath
		}
		cleaned = append(cleaned, full)
	}
	zw := zip.NewWriter(w)
	count := 0
	for _, full := range cleaned {
		info, err := client.Stat(full)
		if err != nil {
			_ = zw.Close()
			return err
		}
		if !info.IsDir() {
			if err := addZipFile(client, zw, full, path.Base(full)); err != nil {
				_ = zw.Close()
				return err
			}
			count++
			continue
		}
		walker := client.Walk(full)
		base := path.Base(full)
		for walker.Step() {
			if err := walker.Err(); err != nil {
				_ = zw.Close()
				return err
			}
			stat := walker.Stat()
			if stat == nil {
				continue
			}
			count++
			if count > maxZipFiles {
				_ = zw.Close()
				return ErrBadPath
			}
			rel := zipName(full, walker.Path(), base)
			if stat.IsDir() {
				if !strings.HasSuffix(rel, "/") {
					rel += "/"
				}
				if _, err := zw.Create(rel); err != nil {
					_ = zw.Close()
					return err
				}
				continue
			}
			if err := addZipFile(client, zw, walker.Path(), rel); err != nil {
				_ = zw.Close()
				return err
			}
		}
	}
	return zw.Close()
}

func (h *Hub) client(id string) (*sftp.Client, string, error) {
	if !h.opts.Enabled {
		return nil, "", ErrDisabled
	}
	sess, err := h.Get(id)
	if err != nil {
		return nil, "", err
	}
	return sess.SFTP()
}

func addZipFile(client *sftp.Client, zw *zip.Writer, full, name string) error {
	file, err := client.Open(full)
	if err != nil {
		return err
	}
	defer file.Close()
	writer, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = io.Copy(writer, file)
	return err
}

func zipName(root, full, base string) string {
	if full == root {
		return base
	}
	prefix := strings.TrimSuffix(root, "/") + "/"
	rel := strings.TrimPrefix(full, prefix)
	return base + "/" + rel
}

func remoteEntry(client *sftp.Client, dir string, info os.FileInfo) files.Entry {
	name := info.Name()
	full := path.Join(dir, name)
	entry := files.Entry{
		Name:    name,
		Path:    full,
		Dir:     info.IsDir(),
		Size:    info.Size(),
		ModTime: info.ModTime(),
		Ext:     strings.ToLower(path.Ext(name)),
		Hidden:  strings.HasPrefix(name, "."),
		Symlink: info.Mode()&os.ModeSymlink != 0,
		Kind:    "file",
	}
	if entry.Symlink && client != nil {
		if target, err := client.Stat(full); err == nil {
			entry.Dir = target.IsDir()
			if !entry.Dir {
				entry.Size = target.Size()
			}
			entry.ModTime = target.ModTime()
		}
	}
	if entry.Dir {
		entry.Kind = "folder"
		entry.Size = 0
		entry.Ext = ""
	}
	return entry
}

func remoteStat(client *sftp.Client, full string) (files.Entry, error) {
	info, err := client.Stat(full)
	if err != nil {
		return files.Entry{}, err
	}
	entry := files.Entry{
		Name:    info.Name(),
		Path:    full,
		Dir:     info.IsDir(),
		Size:    info.Size(),
		ModTime: info.ModTime(),
		Ext:     strings.ToLower(path.Ext(info.Name())),
		Kind:    "file",
	}
	if entry.Dir {
		entry.Kind = "folder"
		entry.Size = 0
		entry.Ext = ""
	}
	if full == "/" {
		entry.Name = "根目录"
		entry.Kind = "drive"
	}
	return entry, nil
}

func remoteCrumbs(p string) []files.Crumb {
	out := []files.Crumb{{Name: "此电脑", Path: ""}}
	if p == "" {
		return out
	}
	out = append(out, files.Crumb{Name: "根目录", Path: "/"})
	if p == "/" {
		return out
	}
	cur := ""
	for _, part := range strings.Split(strings.Trim(p, "/"), "/") {
		if part == "" {
			continue
		}
		cur += "/" + part
		out = append(out, files.Crumb{Name: part, Path: cur})
	}
	return out
}

func remoteParent(p string) string {
	if p == "" || p == "/" {
		return ""
	}
	parent := path.Dir(p)
	if parent == "." || parent == p {
		return ""
	}
	return parent
}

func remoteName(p string) string {
	if p == "" {
		return "此电脑"
	}
	if p == "/" {
		return "根目录"
	}
	return path.Base(p)
}

func cleanRemote(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	raw = strings.ReplaceAll(raw, "\\", "/")
	if strings.ContainsRune(raw, 0) {
		return "", ErrBadPath
	}
	if raw == "" {
		return "", nil
	}
	if !strings.HasPrefix(raw, "/") {
		return "", ErrBadPath
	}
	cleaned := path.Clean(raw)
	if !strings.HasPrefix(cleaned, "/") {
		return "", ErrBadPath
	}
	return cleaned, nil
}

func safeRelative(name string) (string, error) {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	if name == "" || strings.ContainsRune(name, 0) {
		return "", ErrBadPath
	}
	cleaned := path.Clean(name)
	if cleaned == "." || cleaned == ".." || path.IsAbs(cleaned) || strings.HasPrefix(cleaned, "../") {
		return "", ErrBadPath
	}
	return cleaned, nil
}

func validRemoteName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || len(name) > 240 || strings.ContainsRune(name, 0) {
		return ErrBadPath
	}
	if strings.ContainsAny(name, `/\`) {
		return ErrBadPath
	}
	return nil
}

func withinRemote(root, full string) bool {
	root = path.Clean(root)
	full = path.Clean(full)
	if root == "/" {
		return strings.HasPrefix(full, "/")
	}
	return full == root || strings.HasPrefix(full, root+"/")
}
