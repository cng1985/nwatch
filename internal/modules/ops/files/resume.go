package files

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	partSuffix = ".nwatch-part"
	metaSuffix = ".nwatch-part.json"
)

// Resume 是断点续传的当前位置。
type Resume struct {
	Offset int64 `json:"offset"`
	Size   int64 `json:"size"`
	Chunk  int64 `json:"chunk"`
	Done   bool  `json:"done"`
}

type partMeta struct {
	Size int64 `json:"size"`
}

var (
	partMu    sync.Mutex
	partLocks = map[string]*sync.Mutex{}
)

// OpenResume 按目标路径和文件大小查找未完成的上传。大小一致时从已写入的字节继续。
func (s *Manager) OpenResume(dir, name string, size int64) (Resume, error) {
	dest, unlock, err := s.lockPart(dir, name, size)
	if err != nil {
		return Resume{}, err
	}
	defer unlock()
	return openPart(dest, size)
}

// WriteResume 把一段写到指定偏移。偏移必须等于已保存的长度，写完后改成正式文件。
func (s *Manager) WriteResume(dir, name string, offset int64, body io.Reader) (Resume, error) {
	if offset < 0 {
		return Resume{}, ErrOffset
	}
	dest, unlock, err := s.lockPart(dir, name, -1)
	if err != nil {
		return Resume{}, err
	}
	defer unlock()
	meta, err := readMeta(metaPath(dest))
	if err != nil {
		return Resume{}, err
	}
	part := partPath(dest)
	info, err := os.Stat(part)
	if err != nil {
		if os.IsNotExist(err) {
			return Resume{}, ErrOffset
		}
		return Resume{}, err
	}
	if info.Size() != offset || offset > meta.Size {
		return Resume{}, ErrOffset
	}
	file, err := os.OpenFile(part, os.O_WRONLY, 0o644)
	if err != nil {
		if os.IsPermission(err) {
			return Resume{}, ErrDenied
		}
		return Resume{}, err
	}
	writer := &atWriter{file: file, off: offset}
	n, copyErr := io.Copy(writer, io.LimitReader(body, UploadChunk+1))
	closeErr := file.Close()
	if copyErr != nil {
		return Resume{}, copyErr
	}
	if closeErr != nil {
		return Resume{}, closeErr
	}
	if n > UploadChunk {
		_ = os.Truncate(part, offset)
		return Resume{}, ErrTooLarge
	}
	next := offset + n
	if next > meta.Size {
		_ = os.Truncate(part, offset)
		return Resume{}, ErrTooLarge
	}
	if next < meta.Size {
		return Resume{Offset: next, Size: meta.Size, Chunk: UploadChunk}, nil
	}
	if err := commitPart(part, dest); err != nil {
		return Resume{}, err
	}
	_ = os.Remove(metaPath(dest))
	return Resume{Offset: next, Size: meta.Size, Chunk: UploadChunk, Done: true}, nil
}

func (s *Manager) lockPart(dir, name string, size int64) (string, func(), error) {
	if !s.enabled {
		return "", nil, ErrDisabled
	}
	if size > s.maxUpload {
		return "", nil, ErrTooLarge
	}
	full, err := s.resolve(dir)
	if err != nil {
		return "", nil, err
	}
	info, err := os.Stat(full)
	if err != nil {
		return "", nil, err
	}
	if !info.IsDir() {
		return "", nil, ErrNotDir
	}
	dest, err := destInDir(full, name)
	if err != nil {
		return "", nil, err
	}
	if IsPartName(filepath.Base(dest)) {
		return "", nil, ErrBadPath
	}
	partMu.Lock()
	lock := partLocks[dest]
	if lock == nil {
		lock = &sync.Mutex{}
		partLocks[dest] = lock
	}
	partMu.Unlock()
	lock.Lock()
	return dest, lock.Unlock, nil
}

func openPart(dest string, size int64) (Resume, error) {
	if size < 0 {
		return Resume{}, ErrBadPath
	}
	part := partPath(dest)
	metaFile := metaPath(dest)
	view := Resume{Size: size, Chunk: UploadChunk}
	info, err := os.Stat(part)
	if err != nil && !os.IsNotExist(err) {
		return Resume{}, err
	}
	meta, metaErr := readMeta(metaFile)
	match := err == nil && metaErr == nil && meta.Size == size && info.Size() <= size
	if !match {
		if err == nil || metaErr == nil {
			_ = os.Remove(part)
			_ = os.Remove(metaFile)
		}
		if err := writeMeta(metaFile, size); err != nil {
			return Resume{}, err
		}
		file, err := os.OpenFile(part, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
		if err != nil {
			if os.IsPermission(err) {
				return Resume{}, ErrDenied
			}
			return Resume{}, err
		}
		_ = file.Close()
		if size == 0 {
			if err := commitPart(part, dest); err != nil {
				return Resume{}, err
			}
			_ = os.Remove(metaFile)
			view.Done = true
			return view, nil
		}
		return view, nil
	}
	view.Offset = info.Size()
	if view.Offset == size {
		if err := commitPart(part, dest); err != nil {
			return Resume{}, err
		}
		_ = os.Remove(metaFile)
		view.Done = true
	}
	return view, nil
}

func commitPart(part, dest string) error {
	_ = os.Chmod(part, 0o644)
	if err := os.Rename(part, dest); err == nil {
		return nil
	} else if info, statErr := os.Lstat(dest); statErr == nil {
		if info.IsDir() {
			return ErrExists
		}
		if removeErr := os.Remove(dest); removeErr != nil {
			return err
		}
		return os.Rename(part, dest)
	} else {
		return err
	}
}

func partPath(dest string) string { return dest + partSuffix }

func metaPath(dest string) string { return dest + metaSuffix }

func IsPartName(name string) bool {
	return strings.HasSuffix(name, partSuffix) || strings.HasSuffix(name, metaSuffix)
}

func readMeta(path string) (partMeta, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return partMeta{}, err
	}
	var meta partMeta
	if err := json.Unmarshal(raw, &meta); err != nil || meta.Size < 0 {
		return partMeta{}, ErrBadPath
	}
	return meta, nil
}

func writeMeta(path string, size int64) error {
	raw, err := json.Marshal(partMeta{Size: size})
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

type atWriter struct {
	file interface {
		WriteAt([]byte, int64) (int, error)
	}
	off int64
}

func (w *atWriter) Write(p []byte) (int, error) {
	n, err := w.file.WriteAt(p, w.off)
	w.off += int64(n)
	return n, err
}
