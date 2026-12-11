package files

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	maxPathLen     = 4096
	maxNameLen     = 255
	maxListEntries = 5000
	maxBatchPaths  = 200
	maxUploadFiles = 2000
	// UploadChunk 是断点续传时每一段的大小。小于普通请求体上限，失败后可以从已写入的位置继续。
	UploadChunk = 8 << 20
)

var (
	ErrDisabled  = errors.New("电脑文件夹已关闭")
	ErrBadPath   = errors.New("路径不合法")
	ErrOutside   = errors.New("路径超出允许范围")
	ErrNotFound  = errors.New("文件或文件夹不存在")
	ErrNotDir    = errors.New("目标不是文件夹")
	ErrExists    = errors.New("同名文件或文件夹已存在")
	ErrProtected = errors.New("不能修改磁盘根目录")
	ErrDenied    = errors.New("没有权限访问该路径")
	ErrTooLarge  = errors.New("文件超过大小限制")
	ErrOffset    = errors.New("上传位置不一致")
	ErrTooMany   = errors.New("一次选择的文件过多")
	ErrPreview   = errors.New("这个文件不能在页面上预览")
)

// Options 是电脑文件夹的运行参数。Roots 为空时允许访问进程能到达的全部路径。
type Options struct {
	Enabled   bool
	MaxUpload int64
	Roots     []string
	DataDir   string
}

// Service 访问本机文件系统。路径都会清理并解析符号链接，配置了根目录时不能越界。
type Service struct {
	enabled   bool
	maxUpload int64
	roots     []string
	dataDir   string
}

func New(opts Options) *Service {
	maxUpload := opts.MaxUpload
	if maxUpload <= 0 {
		maxUpload = 256 << 20
	}
	roots := make([]string, 0, len(opts.Roots))
	seen := map[string]struct{}{}
	for _, root := range opts.Roots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		root = filepath.Clean(root)
		if real, err := filepath.EvalSymlinks(root); err == nil {
			root = filepath.Clean(real)
		}
		key := foldKey(root)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		roots = append(roots, root)
	}
	data := strings.TrimSpace(opts.DataDir)
	if data != "" {
		data = filepath.Clean(data)
	}
	return &Service{enabled: opts.Enabled, maxUpload: maxUpload, roots: roots, dataDir: data}
}

func (s *Service) resolve(input string) (string, error) {
	input = strings.TrimSpace(input)
	if input == "" || len(input) > maxPathLen || strings.ContainsRune(input, 0) {
		return "", ErrBadPath
	}
	cleaned := filepath.Clean(input)
	if !filepath.IsAbs(cleaned) {
		return "", ErrBadPath
	}
	if _, err := os.Lstat(cleaned); err != nil {
		if os.IsNotExist(err) {
			return "", ErrNotFound
		}
		if os.IsPermission(err) {
			return "", ErrDenied
		}
		return "", err
	}
	full, err := filepath.EvalSymlinks(cleaned)
	if err != nil {
		if os.IsPermission(err) {
			return "", ErrDenied
		}
		if os.IsNotExist(err) {
			return "", ErrNotFound
		}
		return "", err
	}
	full = filepath.Clean(full)
	if !s.allowed(full) {
		return "", ErrOutside
	}
	return full, nil
}

func (s *Service) allowed(full string) bool {
	if len(s.roots) == 0 {
		return true
	}
	for _, root := range s.roots {
		if within(root, full) {
			return true
		}
	}
	return false
}

func (s *Service) protected(full string) bool {
	if isDriveRoot(full) {
		return true
	}
	for _, root := range s.roots {
		if samePath(root, full) {
			return true
		}
	}
	return false
}

func within(root, full string) bool {
	root = filepath.Clean(root)
	full = filepath.Clean(full)
	if samePath(root, full) {
		return true
	}
	rel, err := filepath.Rel(root, full)
	if err != nil {
		return false
	}
	sep := string(filepath.Separator)
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+sep)
}

func samePath(a, b string) bool {
	a = filepath.Clean(a)
	b = filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func foldKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

func isDriveRoot(p string) bool {
	p = filepath.Clean(p)
	if p == string(filepath.Separator) {
		return true
	}
	vol := filepath.VolumeName(p)
	if vol == "" {
		return false
	}
	rest := strings.TrimPrefix(p, vol)
	rest = strings.Trim(rest, `/\`)
	return rest == ""
}

func driveLabel(path string) string {
	if runtime.GOOS == "windows" {
		vol := strings.TrimRight(filepath.VolumeName(path), `:\`)
		if vol == "" {
			vol = "?"
		}
		return "本地磁盘 (" + vol + ":)"
	}
	return "根目录"
}

func rootLabel(path string, roots []string) string {
	if isDriveRoot(path) {
		return driveLabel(path)
	}
	base := filepath.Base(path)
	count := 0
	for _, other := range roots {
		if strings.EqualFold(filepath.Base(other), base) {
			count++
		}
	}
	if count > 1 || base == "" || base == "." || base == string(filepath.Separator) {
		return path
	}
	return base
}

func (s *Service) parent(path string) string {
	if strings.TrimSpace(path) == "" || isDriveRoot(path) {
		return ""
	}
	for _, root := range s.roots {
		if samePath(root, path) {
			return ""
		}
	}
	return filepath.Dir(filepath.Clean(path))
}

func (s *Service) crumbs(path string) []Crumb {
	out := []Crumb{{Name: "此电脑", Path: ""}}
	if strings.TrimSpace(path) == "" {
		return out
	}
	path = filepath.Clean(path)
	if len(s.roots) > 0 {
		base := ""
		for _, root := range s.roots {
			if within(root, path) && len(root) > len(base) {
				base = root
			}
		}
		if base != "" {
			out = append(out, Crumb{Name: rootLabel(base, s.roots), Path: base})
			if samePath(base, path) {
				return out
			}
			rel, err := filepath.Rel(base, path)
			if err != nil {
				return out
			}
			cur := base
			for _, part := range strings.Split(rel, string(filepath.Separator)) {
				if part == "" || part == "." {
					continue
				}
				cur = filepath.Join(cur, part)
				out = append(out, Crumb{Name: part, Path: cur})
			}
			return out
		}
	}
	vol := filepath.VolumeName(path)
	var cur, rest string
	if vol != "" {
		root := vol + string(filepath.Separator)
		out = append(out, Crumb{Name: driveLabel(root), Path: root})
		rest = strings.Trim(strings.TrimPrefix(path, vol), `/\`)
		cur = root
	} else {
		out = append(out, Crumb{Name: "根目录", Path: string(filepath.Separator)})
		rest = strings.Trim(path, string(filepath.Separator))
		cur = string(filepath.Separator)
	}
	if rest == "" {
		return out
	}
	for _, part := range strings.Split(rest, string(filepath.Separator)) {
		if part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		out = append(out, Crumb{Name: part, Path: cur})
	}
	return out
}

func baseLabel(path string) string {
	if strings.TrimSpace(path) == "" {
		return "此电脑"
	}
	if isDriveRoot(path) {
		return driveLabel(path)
	}
	return filepath.Base(path)
}

func validBaseName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || len(name) > maxNameLen || strings.ContainsRune(name, 0) {
		return ErrBadPath
	}
	if strings.ContainsAny(name, `/\`) {
		return ErrBadPath
	}
	if runtime.GOOS == "windows" {
		if strings.ContainsRune(name, ':') || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
			return ErrBadPath
		}
		if reservedWindows(name) {
			return ErrBadPath
		}
	}
	return nil
}

func reservedWindows(name string) bool {
	base := strings.ToUpper(name)
	if ext := filepath.Ext(base); ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' && base[3] <= '9' {
		return true
	}
	return false
}

func safeRelative(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsRune(name, 0) || len(name) > maxPathLen {
		return "", ErrBadPath
	}
	name = strings.ReplaceAll(name, `\`, `/`)
	if strings.HasPrefix(name, "/") || (len(name) >= 2 && name[1] == ':') {
		return "", ErrBadPath
	}
	cleaned := path.Clean(name)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, ":") && runtime.GOOS == "windows" {
		return "", ErrBadPath
	}
	for _, part := range strings.Split(cleaned, "/") {
		if err := validBaseName(part); err != nil {
			return "", err
		}
	}
	return cleaned, nil
}

func publicMessage(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrBadPath):
		return ErrBadPath.Error()
	case errors.Is(err, ErrOutside):
		return ErrOutside.Error()
	case errors.Is(err, ErrNotFound):
		return ErrNotFound.Error()
	case errors.Is(err, ErrNotDir):
		return ErrNotDir.Error()
	case errors.Is(err, ErrExists):
		return ErrExists.Error()
	case errors.Is(err, ErrProtected):
		return ErrProtected.Error()
	case errors.Is(err, ErrDenied):
		return ErrDenied.Error()
	case errors.Is(err, ErrTooLarge):
		return ErrTooLarge.Error()
	case errors.Is(err, ErrTooMany):
		return ErrTooMany.Error()
	case os.IsPermission(err):
		return ErrDenied.Error()
	case os.IsNotExist(err):
		return ErrNotFound.Error()
	default:
		return "操作失败"
	}
}
