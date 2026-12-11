package files

import (
	"archive/zip"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	maxZipFiles = 20000
	maxZipBytes = int64(4) << 30
)

// Bundle 是一次下载。File 非空时直接发送该文件，否则把 Sources 打成 zip。
type Bundle struct {
	Name    string
	File    string
	Sources []string
}

// Bundle 整理要下载的路径。单个文件直接发送，文件夹或多个项目打包。
func (s *Manager) Bundle(paths []string) (Bundle, error) {
	if !s.enabled {
		return Bundle{}, ErrDisabled
	}
	if len(paths) == 0 || len(paths) > maxBatchPaths {
		return Bundle{}, ErrBadPath
	}
	resolved := make([]string, 0, len(paths))
	for _, item := range paths {
		full, err := s.resolve(item)
		if err != nil {
			return Bundle{}, err
		}
		resolved = append(resolved, full)
	}
	if len(resolved) == 1 {
		info, err := os.Lstat(resolved[0])
		if err != nil {
			return Bundle{}, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			info, err = os.Stat(resolved[0])
			if err != nil {
				return Bundle{}, err
			}
		}
		if !info.IsDir() {
			if !info.Mode().IsRegular() {
				return Bundle{}, ErrBadPath
			}
			return Bundle{Name: info.Name(), File: resolved[0]}, nil
		}
		return Bundle{Name: info.Name() + ".zip", Sources: resolved}, nil
	}
	return Bundle{Name: "文件.zip", Sources: resolved}, nil
}

// WriteZip 把已经解析过的路径写入 zip。调用前应先检查体积。
func WriteZip(w io.Writer, sources []string) error {
	if err := checkZipBudget(sources); err != nil {
		return err
	}
	zw := zip.NewWriter(w)
	used := map[string]int{}
	for _, source := range sources {
		info, err := os.Lstat(source)
		if err != nil {
			_ = zw.Close()
			return err
		}
		name := uniqueZipName(used, filepath.Base(source))
		if err := addSource(zw, source, name, info); err != nil {
			_ = zw.Close()
			return err
		}
	}
	return zw.Close()
}

func checkZipBudget(sources []string) error {
	var files int
	var total int64
	for _, source := range sources {
		err := filepath.WalkDir(source, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if os.IsPermission(err) && p != source {
					return nil
				}
				return err
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			if info.Mode()&os.ModeSymlink != 0 {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if info.IsDir() {
				return nil
			}
			if !info.Mode().IsRegular() {
				return nil
			}
			files++
			total += info.Size()
			if files > maxZipFiles || total > maxZipBytes {
				return ErrTooLarge
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func addSource(zw *zip.Writer, source, zipRoot string, info os.FileInfo) error {
	if info.Mode()&os.ModeSymlink != 0 || (!info.IsDir() && !info.Mode().IsRegular()) {
		return nil
	}
	if !info.IsDir() {
		return addRegular(zw, source, zipRoot, info)
	}
	return filepath.WalkDir(source, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsPermission(err) && p != source {
				return nil
			}
			return err
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.Mode()&os.ModeSymlink != 0 || (!info.IsDir() && !info.Mode().IsRegular()) {
			if info.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		name := zipRoot
		if p != source {
			rel, err := filepath.Rel(source, p)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if rel == ".." || strings.HasPrefix(rel, "../") {
				return ErrBadPath
			}
			name = path.Join(zipRoot, rel)
		}
		if info.IsDir() {
			if !strings.HasSuffix(name, "/") {
				name += "/"
			}
			hdr, err := zip.FileInfoHeader(info)
			if err != nil {
				return err
			}
			hdr.Name = name
			hdr.Method = zip.Store
			_, err = zw.CreateHeader(hdr)
			return err
		}
		return addRegular(zw, p, name, info)
	})
}

func addRegular(zw *zip.Writer, disk, name string, info os.FileInfo) error {
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = filepath.ToSlash(name)
	hdr.Method = zip.Deflate
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	file, err := os.Open(disk)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = io.Copy(w, file)
	return err
}

func uniqueZipName(used map[string]int, name string) string {
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = "文件"
	}
	if used[name] == 0 {
		used[name] = 1
		return name
	}
	used[name]++
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	return base + " (" + itoa(used[name]) + ")" + ext
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [16]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
