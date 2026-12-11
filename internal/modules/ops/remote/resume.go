package remote

import (
	"encoding/json"
	"io"
	"os"
	"path"
	"sync"

	"github.com/cng1985/nwatch/internal/modules/ops/files"
	"github.com/pkg/sftp"
)

const (
	partSuffix = ".nwatch-part"
	metaSuffix = ".nwatch-part.json"
)

var (
	partMu    sync.Mutex
	partLocks = map[string]*sync.Mutex{}
)

// OpenResume 按远程路径和文件大小继续未完成的上传。
func (h *Hub) OpenResume(id, dir, name string, size int64) (files.Resume, error) {
	client, dest, unlock, err := h.lockUpload(id, dir, name, size)
	if err != nil {
		return files.Resume{}, err
	}
	defer unlock()
	return openRemotePart(client, dest, size)
}

// WriteResume 把一段写到远程文件的指定偏移。
func (h *Hub) WriteResume(id, dir, name string, offset int64, body io.Reader) (files.Resume, error) {
	if offset < 0 {
		return files.Resume{}, ErrOffset
	}
	client, dest, unlock, err := h.lockUpload(id, dir, name, -1)
	if err != nil {
		return files.Resume{}, err
	}
	defer unlock()
	meta, err := readRemoteMeta(client, dest+metaSuffix)
	if err != nil {
		return files.Resume{}, err
	}
	part := dest + partSuffix
	info, err := client.Stat(part)
	if err != nil {
		return files.Resume{}, ErrOffset
	}
	if info.Size() != offset || offset > meta.Size {
		return files.Resume{}, ErrOffset
	}
	file, err := client.OpenFile(part, os.O_RDWR)
	if err != nil {
		return files.Resume{}, err
	}
	writer := &atWriter{file: file, off: offset}
	n, copyErr := io.Copy(writer, io.LimitReader(body, files.UploadChunk+1))
	closeErr := file.Close()
	if copyErr != nil {
		return files.Resume{}, copyErr
	}
	if closeErr != nil {
		return files.Resume{}, closeErr
	}
	if n > files.UploadChunk || offset+n > meta.Size {
		_ = client.Truncate(part, offset)
		return files.Resume{}, ErrTooLarge
	}
	next := offset + n
	if next < meta.Size {
		return files.Resume{Offset: next, Size: meta.Size, Chunk: files.UploadChunk}, nil
	}
	if err := commitRemotePart(client, part, dest); err != nil {
		return files.Resume{}, err
	}
	_ = client.Remove(dest + metaSuffix)
	return files.Resume{Offset: next, Size: meta.Size, Chunk: files.UploadChunk, Done: true}, nil
}

func (h *Hub) lockUpload(id, dir, name string, size int64) (*sftp.Client, string, func(), error) {
	if size > h.opts.MaxUpload {
		return nil, "", nil, ErrTooLarge
	}
	client, _, err := h.client(id)
	if err != nil {
		return nil, "", nil, err
	}
	parent, err := cleanRemote(dir)
	if err != nil || parent == "" {
		return nil, "", nil, ErrBadPath
	}
	rel, err := safeRelative(name)
	if err != nil {
		return nil, "", nil, err
	}
	if files.IsPartName(path.Base(rel)) {
		return nil, "", nil, ErrBadPath
	}
	dest := path.Join(parent, rel)
	if !withinRemote(parent, dest) {
		return nil, "", nil, ErrBadPath
	}
	info, err := client.Stat(parent)
	if err != nil || !info.IsDir() {
		return nil, "", nil, ErrBadPath
	}
	if path.Dir(dest) != parent {
		if err := client.MkdirAll(path.Dir(dest)); err != nil {
			return nil, "", nil, err
		}
	}
	key := id + "\x00" + dest
	partMu.Lock()
	lock := partLocks[key]
	if lock == nil {
		lock = &sync.Mutex{}
		partLocks[key] = lock
	}
	partMu.Unlock()
	lock.Lock()
	return client, dest, lock.Unlock, nil
}

func openRemotePart(client *sftp.Client, dest string, size int64) (files.Resume, error) {
	if size < 0 {
		return files.Resume{}, ErrBadPath
	}
	part := dest + partSuffix
	metaFile := dest + metaSuffix
	view := files.Resume{Size: size, Chunk: files.UploadChunk}
	info, statErr := client.Stat(part)
	meta, metaErr := readRemoteMeta(client, metaFile)
	match := statErr == nil && metaErr == nil && meta.Size == size && info.Size() <= size
	if !match {
		_ = client.Remove(part)
		_ = client.Remove(metaFile)
		if err := writeRemoteMeta(client, metaFile, size); err != nil {
			return files.Resume{}, err
		}
		file, err := client.OpenFile(part, os.O_RDWR|os.O_CREATE|os.O_TRUNC)
		if err != nil {
			return files.Resume{}, err
		}
		_ = file.Close()
		if size == 0 {
			if err := commitRemotePart(client, part, dest); err != nil {
				return files.Resume{}, err
			}
			_ = client.Remove(metaFile)
			view.Done = true
		}
		return view, nil
	}
	view.Offset = info.Size()
	if view.Offset == size {
		if err := commitRemotePart(client, part, dest); err != nil {
			return files.Resume{}, err
		}
		_ = client.Remove(metaFile)
		view.Done = true
	}
	return view, nil
}

func commitRemotePart(client *sftp.Client, part, dest string) error {
	_ = client.Remove(dest)
	return client.Rename(part, dest)
}

type remoteMeta struct {
	Size int64 `json:"size"`
}

func readRemoteMeta(client *sftp.Client, path string) (remoteMeta, error) {
	file, err := client.Open(path)
	if err != nil {
		return remoteMeta{}, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 256))
	if err != nil {
		return remoteMeta{}, err
	}
	var meta remoteMeta
	if err := json.Unmarshal(raw, &meta); err != nil || meta.Size < 0 {
		return remoteMeta{}, ErrBadPath
	}
	return meta, nil
}

func writeRemoteMeta(client *sftp.Client, path string, size int64) error {
	raw, err := json.Marshal(remoteMeta{Size: size})
	if err != nil {
		return err
	}
	file, err := client.Create(path)
	if err != nil {
		return err
	}
	_, err = file.Write(raw)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	return closeErr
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
