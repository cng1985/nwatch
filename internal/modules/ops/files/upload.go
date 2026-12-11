package files

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Upload 把一批文件写进已经解析过的目录。
type Upload struct {
	dir   string
	max   int64
	saved int
	bytes int64
}

// UploadResult 是一次上传的结果。
type UploadResult struct {
	Dir   string `json:"dir"`
	Saved int    `json:"saved"`
	Bytes int64  `json:"bytes"`
}

// BeginUpload 确认目标目录存在且可写范围合法。
func (s *Manager) BeginUpload(dir string) (*Upload, error) {
	if !s.enabled {
		return nil, ErrDisabled
	}
	full, err := s.resolve(dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(full)
	if err != nil {
		if os.IsPermission(err) {
			return nil, ErrDenied
		}
		return nil, err
	}
	if !info.IsDir() {
		return nil, ErrNotDir
	}
	return &Upload{dir: full, max: s.maxUpload}, nil
}

// Save 按相对路径写入一个文件。同名普通文件会被覆盖，符号链接只会被替换，不会跟着写到链接外面。
func (u *Upload) Save(name string, body io.Reader) error {
	if u == nil {
		return ErrBadPath
	}
	if u.saved >= maxUploadFiles {
		return ErrTooMany
	}
	dest, err := destInDir(u.dir, name)
	if err != nil {
		return err
	}
	n, err := writeFile(dest, body, u.max)
	if err != nil {
		return err
	}
	u.saved++
	u.bytes += n
	return nil
}

// Result 返回已经成功写入的数量。
func (u *Upload) Result() UploadResult {
	if u == nil {
		return UploadResult{}
	}
	return UploadResult{Dir: u.dir, Saved: u.saved, Bytes: u.bytes}
}

func destInDir(dir, name string) (string, error) {
	rel, err := safeRelative(name)
	if err != nil {
		return "", err
	}
	parent := dir
	base := filepath.Base(rel)
	if slash := strings.LastIndex(rel, "/"); slash >= 0 {
		nested := filepath.Join(dir, filepath.FromSlash(rel[:slash]))
		if err := mkdirAllWithin(dir, nested); err != nil {
			return "", err
		}
		realParent, err := filepath.EvalSymlinks(nested)
		if err != nil {
			return "", err
		}
		if !within(dir, realParent) {
			return "", ErrOutside
		}
		parent = filepath.Clean(realParent)
		base = rel[slash+1:]
	}
	if err := validBaseName(base); err != nil {
		return "", err
	}
	dest := filepath.Join(parent, base)
	if !within(dir, dest) {
		return "", ErrOutside
	}
	return dest, nil
}

func mkdirAllWithin(root, dir string) error {
	root = filepath.Clean(root)
	dir = filepath.Clean(dir)
	if !within(root, dir) {
		return ErrBadPath
	}
	if samePath(root, dir) {
		return nil
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return ErrBadPath
	}
	cur := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		if err := validBaseName(part); err != nil {
			return err
		}
		next := filepath.Join(cur, part)
		info, err := os.Lstat(next)
		if err != nil {
			if !os.IsNotExist(err) {
				return err
			}
			if err := os.Mkdir(next, 0o755); err != nil && !os.IsExist(err) {
				if os.IsPermission(err) {
					return ErrDenied
				}
				return err
			}
			cur = next
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			real, err := filepath.EvalSymlinks(next)
			if err != nil {
				return err
			}
			real = filepath.Clean(real)
			if !within(root, real) {
				return ErrOutside
			}
			cur = real
			continue
		}
		if !info.IsDir() {
			return ErrExists
		}
		cur = next
	}
	return nil
}

func writeFile(dest string, body io.Reader, max int64) (int64, error) {
	info, err := os.Lstat(dest)
	if err == nil {
		if info.IsDir() {
			return 0, ErrExists
		}
	} else if !os.IsNotExist(err) {
		return 0, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".nwatch-upload-*")
	if err != nil {
		if os.IsPermission(err) {
			return 0, ErrDenied
		}
		return 0, err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()
	n, err := io.Copy(tmp, io.LimitReader(body, max+1))
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return 0, err
	}
	if n > max {
		return 0, ErrTooLarge
	}
	_ = os.Chmod(tmpName, 0o644)
	if err := os.Rename(tmpName, dest); err != nil {
		if _, statErr := os.Lstat(dest); statErr == nil {
			if info, statErr := os.Lstat(dest); statErr == nil && info.IsDir() {
				return 0, ErrExists
			}
			if removeErr := os.Remove(dest); removeErr != nil {
				return 0, err
			}
			if renameErr := os.Rename(tmpName, dest); renameErr != nil {
				return 0, renameErr
			}
		} else {
			return 0, err
		}
	}
	ok = true
	return n, nil
}
