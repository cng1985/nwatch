package files

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Crumb 是地址栏上的一层。
type Crumb struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// Entry 是列表中的一项。
type Entry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	Dir     bool      `json:"dir"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
	Ext     string    `json:"ext"`
	Hidden  bool      `json:"hidden"`
	Symlink bool      `json:"symlink"`
	Kind    string    `json:"kind"`
}

// Place 是左侧的快捷位置或磁盘。
type Place struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	Kind string `json:"kind"`
}

// PlacesResult 是文件夹首页需要的位置。
type PlacesResult struct {
	Enabled   bool    `json:"enabled"`
	Separator string  `json:"separator"`
	Home      string  `json:"home"`
	MaxUpload int64   `json:"maxUpload"`
	Places    []Place `json:"places"`
	Drives    []Place `json:"drives"`
	Reason    string  `json:"reason,omitempty"`
}

// ListResult 是一个目录的内容。
type ListResult struct {
	Enabled   bool    `json:"enabled"`
	Path      string  `json:"path"`
	Parent    string  `json:"parent"`
	Name      string  `json:"name"`
	Computer  bool    `json:"computer"`
	Truncated bool    `json:"truncated"`
	Crumbs    []Crumb `json:"crumbs"`
	Items     []Entry `json:"items"`
}

// DeleteFailure 是批量删除里失败的一项。
type DeleteFailure struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

// DeleteResult 是批量删除的结果。
type DeleteResult struct {
	Deleted int             `json:"deleted"`
	Failed  []DeleteFailure `json:"failed"`
}

// Places 返回快捷访问和磁盘。功能关闭时不报错，由页面展示原因。
func (s *Service) Places() PlacesResult {
	if !s.enabled {
		return PlacesResult{Enabled: false, Places: []Place{}, Drives: []Place{}, Reason: ErrDisabled.Error()}
	}
	home, _ := os.UserHomeDir()
	places := make([]Place, 0, 6)
	seen := map[string]struct{}{}
	add := func(id, name, path, kind string) {
		if kind != "computer" {
			if strings.TrimSpace(path) == "" {
				return
			}
			info, err := os.Stat(path)
			if err != nil || !info.IsDir() {
				return
			}
			real := path
			if resolved, err := filepath.EvalSymlinks(path); err == nil {
				real = filepath.Clean(resolved)
			}
			if !s.allowed(real) {
				return
			}
			path = real
			if _, ok := seen[foldKey(path)]; ok {
				return
			}
			seen[foldKey(path)] = struct{}{}
		}
		places = append(places, Place{ID: id, Name: name, Path: path, Kind: kind})
	}
	add("computer", "此电脑", "", "computer")
	add("home", "主目录", home, "home")
	if home != "" {
		add("desktop", "桌面", firstExisting(filepath.Join(home, "Desktop"), filepath.Join(home, "桌面")), "desktop")
		add("documents", "文档", firstExisting(filepath.Join(home, "Documents"), filepath.Join(home, "文档")), "documents")
		add("downloads", "下载", firstExisting(filepath.Join(home, "Downloads"), filepath.Join(home, "下载")), "downloads")
	}
	add("data", "数据目录", s.dataDir, "data")
	drives := make([]Place, 0)
	for _, item := range s.computerEntries() {
		drives = append(drives, Place{ID: "drive", Name: item.Name, Path: item.Path, Kind: item.Kind})
	}
	return PlacesResult{
		Enabled:   true,
		Separator: string(filepath.Separator),
		Home:      home,
		MaxUpload: s.maxUpload,
		Places:    places,
		Drives:    drives,
	}
}

// List 列出目录。path 为空时表示「此电脑」。
func (s *Service) List(path string, showHidden bool) (ListResult, error) {
	if !s.enabled {
		return ListResult{}, ErrDisabled
	}
	if strings.TrimSpace(path) == "" {
		items := s.computerEntries()
		return ListResult{
			Enabled:  true,
			Name:     "此电脑",
			Computer: true,
			Crumbs:   s.crumbs(""),
			Items:    items,
		}, nil
	}
	full, err := s.resolve(path)
	if err != nil {
		return ListResult{}, err
	}
	info, err := os.Stat(full)
	if err != nil {
		if os.IsPermission(err) {
			return ListResult{}, ErrDenied
		}
		if os.IsNotExist(err) {
			return ListResult{}, ErrNotFound
		}
		return ListResult{}, err
	}
	if !info.IsDir() {
		return ListResult{}, ErrNotDir
	}
	dirEntries, err := os.ReadDir(full)
	if err != nil {
		if os.IsPermission(err) {
			return ListResult{}, ErrDenied
		}
		return ListResult{}, err
	}
	items := make([]Entry, 0, len(dirEntries))
	for _, item := range dirEntries {
		entry := entryFrom(full, item)
		if IsPartName(entry.Name) || (entry.Hidden && !showHidden) {
			continue
		}
		items = append(items, entry)
	}
	slices.SortFunc(items, func(a, b Entry) int {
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
	return ListResult{
		Enabled:   true,
		Path:      full,
		Parent:    s.parent(full),
		Name:      baseLabel(full),
		Truncated: truncated,
		Crumbs:    s.crumbs(full),
		Items:     items,
	}, nil
}

// Mkdir 在目录下新建文件夹。
func (s *Service) Mkdir(parent, name string) (Entry, error) {
	if !s.enabled {
		return Entry{}, ErrDisabled
	}
	name = strings.TrimSpace(name)
	if err := validBaseName(name); err != nil {
		return Entry{}, err
	}
	dir, err := s.resolve(parent)
	if err != nil {
		return Entry{}, err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return Entry{}, err
	}
	if !info.IsDir() {
		return Entry{}, ErrNotDir
	}
	dest := filepath.Join(dir, name)
	if !within(dir, dest) {
		return Entry{}, ErrBadPath
	}
	if _, err := os.Lstat(dest); err == nil {
		return Entry{}, ErrExists
	} else if !os.IsNotExist(err) {
		return Entry{}, err
	}
	if err := os.Mkdir(dest, 0o755); err != nil {
		if os.IsPermission(err) {
			return Entry{}, ErrDenied
		}
		return Entry{}, err
	}
	return fileEntry(dest)
}

// Rename 只修改同一目录下的名称。
func (s *Service) Rename(path, name string) (Entry, error) {
	if !s.enabled {
		return Entry{}, ErrDisabled
	}
	name = strings.TrimSpace(name)
	if err := validBaseName(name); err != nil {
		return Entry{}, err
	}
	full, err := s.resolve(path)
	if err != nil {
		return Entry{}, err
	}
	if s.protected(full) {
		return Entry{}, ErrProtected
	}
	dest := filepath.Join(filepath.Dir(full), name)
	if !s.allowed(dest) || !within(filepath.Dir(full), dest) {
		return Entry{}, ErrBadPath
	}
	if samePath(full, dest) {
		return fileEntry(full)
	}
	if _, err := os.Lstat(dest); err == nil {
		return Entry{}, ErrExists
	} else if !os.IsNotExist(err) {
		return Entry{}, err
	}
	if err := os.Rename(full, dest); err != nil {
		if os.IsPermission(err) {
			return Entry{}, ErrDenied
		}
		return Entry{}, err
	}
	return fileEntry(dest)
}

// Delete 删除文件或文件夹。磁盘根和配置的根目录不能删。
func (s *Service) Delete(paths []string) (DeleteResult, error) {
	if !s.enabled {
		return DeleteResult{}, ErrDisabled
	}
	if len(paths) == 0 || len(paths) > maxBatchPaths {
		return DeleteResult{}, ErrBadPath
	}
	result := DeleteResult{Failed: []DeleteFailure{}}
	for _, item := range paths {
		if err := s.removeOne(item); err != nil {
			result.Failed = append(result.Failed, DeleteFailure{Path: item, Error: publicMessage(err)})
			continue
		}
		result.Deleted++
	}
	return result, nil
}

func (s *Service) removeOne(path string) error {
	full, err := s.resolve(path)
	if err != nil {
		return err
	}
	if s.protected(full) {
		return ErrProtected
	}
	if err := os.RemoveAll(full); err != nil {
		if os.IsPermission(err) {
			return ErrDenied
		}
		return err
	}
	return nil
}

func (s *Service) computerEntries() []Entry {
	if len(s.roots) > 0 {
		items := make([]Entry, 0, len(s.roots))
		for _, root := range s.roots {
			info, err := os.Stat(root)
			if err != nil || !info.IsDir() {
				continue
			}
			items = append(items, Entry{
				Name:    rootLabel(root, s.roots),
				Path:    root,
				Dir:     true,
				Kind:    "drive",
				ModTime: info.ModTime(),
			})
		}
		if items == nil {
			return []Entry{}
		}
		return items
	}
	items := listSystemDrives()
	if items == nil {
		return []Entry{}
	}
	return items
}

func entryFrom(dir string, item os.DirEntry) Entry {
	name := item.Name()
	full := filepath.Join(dir, name)
	entry := Entry{
		Name:   name,
		Path:   full,
		Dir:    item.IsDir(),
		Ext:    strings.ToLower(filepath.Ext(name)),
		Hidden: hiddenName(name) || extraHidden(full),
		Kind:   "file",
	}
	info, err := item.Info()
	if err == nil {
		entry.Size = info.Size()
		entry.ModTime = info.ModTime()
		entry.Symlink = info.Mode()&os.ModeSymlink != 0
	}
	if entry.Symlink {
		if target, err := os.Stat(full); err == nil {
			entry.Dir = target.IsDir()
			entry.Size = target.Size()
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

func fileEntry(full string) (Entry, error) {
	info, err := os.Lstat(full)
	if err != nil {
		return Entry{}, err
	}
	entry := Entry{
		Name:    info.Name(),
		Path:    full,
		Dir:     info.IsDir(),
		Size:    info.Size(),
		ModTime: info.ModTime(),
		Ext:     strings.ToLower(filepath.Ext(info.Name())),
		Hidden:  hiddenName(info.Name()) || extraHidden(full),
		Symlink: info.Mode()&os.ModeSymlink != 0,
		Kind:    "file",
	}
	if entry.Dir || (entry.Symlink && dirTarget(full)) {
		entry.Dir = true
		entry.Kind = "folder"
		entry.Size = 0
		entry.Ext = ""
	}
	return entry, nil
}

func dirTarget(full string) bool {
	info, err := os.Stat(full)
	return err == nil && info.IsDir()
}

func hiddenName(name string) bool {
	return strings.HasPrefix(name, ".") && name != "." && name != ".."
}

func firstExisting(paths ...string) string {
	for _, item := range paths {
		if strings.TrimSpace(item) == "" {
			continue
		}
		info, err := os.Stat(item)
		if err == nil && info.IsDir() {
			return item
		}
	}
	return ""
}
