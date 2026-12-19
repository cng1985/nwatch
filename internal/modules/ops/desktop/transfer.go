package desktop

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"
)

// 上传的文件先放在本机的暂存目录里，再作为剪贴板内容交给 Windows，
// 在 Windows 里粘贴时才真正传过去。下载是反过来：Windows 里复制，这里按段取回。

const (
	remoteChunk      = 256 << 10
	remoteChunkSmall = 32 << 10
	// 一条会话里暂存的文件总量，最多是单个文件上限的这么多倍。
	stagedFactor    = 4
	maxBatchFiles   = 5000
	maxOpenBatches  = 4
	maxListedFiles  = 100
	downloadZipName = "远程桌面文件.zip"
)

var (
	ErrTransferOff  = errors.New("这台管理台没有打开远程桌面的文件传输")
	ErrUploadGone   = errors.New("这次上传已经失效，请重新上传")
	ErrUploadPath   = errors.New("文件名不正确")
	ErrUploadBig    = errors.New("文件超过上传大小限制")
	ErrUploadMany   = errors.New("一次最多上传 5000 个文件和文件夹")
	ErrUploadEmpty  = errors.New("没有可以上传的文件")
	ErrUploadBusy   = errors.New("还有没完成的上传，请稍后再试")
	ErrUploadOffset = errors.New("上传位置对不上")
	ErrUploadFull   = errors.New("这条远程桌面暂存的文件太多了，先在远程电脑里粘贴完，或者断开重连")
)

type upload struct {
	id      string
	dir     string
	entries int
	bytes   int64
	done    bool
}

// UploadResult 是一次上传放到远程剪贴板之后的结果。
type UploadResult struct {
	Count int   `json:"count"`
	Files int   `json:"files"`
	Size  int64 `json:"size"`
}

// RemoteItem 是远程电脑复制的一个文件或文件夹。只列最上面一层。
type RemoteItem struct {
	Index int    `json:"index"`
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Dir   bool   `json:"dir"`
}

// RemoteList 是远程电脑剪贴板里的文件。
type RemoteList struct {
	Seq   uint32       `json:"seq"`
	Count int          `json:"count"`
	Size  int64        `json:"size"`
	Items []RemoteItem `json:"items"`
	More  bool         `json:"more"`
}

var winReserved = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// cleanWinName 把一个文件名改成 Windows 能接受的样子。改不出来时返回空。
func cleanWinName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 0x20, r == 0x7f:
			b.WriteByte('_')
		case strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimRight(strings.TrimLeft(b.String(), " "), " .")
	if out == "" || out == "." || out == ".." {
		return ""
	}
	stem := out
	if i := strings.IndexByte(stem, '.'); i >= 0 {
		stem = stem[:i]
	}
	if winReserved[strings.ToUpper(strings.TrimSpace(stem))] {
		out = "_" + out
	}
	return out
}

// cleanWinPath 整理浏览器给的相对路径。返回用斜杠分隔、每一段都能在 Windows 上建出来的路径。
func cleanWinPath(rel string) (string, error) {
	rel = strings.ReplaceAll(rel, `\`, "/")
	var parts []string
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return "", ErrUploadPath
		}
		clean := cleanWinName(seg)
		if clean == "" {
			return "", ErrUploadPath
		}
		parts = append(parts, clean)
	}
	if len(parts) == 0 {
		return "", ErrUploadPath
	}
	out := strings.Join(parts, "/")
	if len(utf16.Encode([]rune(out))) > clipNameMax {
		return "", ErrClipName
	}
	return out, nil
}

// scanBatch 把暂存目录整理成给 Windows 的文件清单。文件夹排在它里面的内容前面。
func scanBatch(root string) ([]ClipFile, int64, error) {
	var out []ClipFile
	var total int64
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !entry.IsDir() && !info.Mode().IsRegular() {
			return nil
		}
		if len(out) >= maxBatchFiles {
			return ErrUploadMany
		}
		item := ClipFile{
			Name:    strings.ReplaceAll(filepath.ToSlash(rel), "/", `\`),
			Dir:     entry.IsDir(),
			ModTime: info.ModTime(),
			Path:    path,
		}
		if !item.Dir {
			item.Size = info.Size()
			total += item.Size
		}
		out = append(out, item)
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func (h *Hub) maxUpload() int64 {
	if h.opts.MaxUpload > 0 {
		return h.opts.MaxUpload
	}
	return 2 << 30
}

func (h *Hub) transferBase() string {
	if h.opts.TransferDir != "" {
		return h.opts.TransferDir
	}
	return filepath.Join(os.TempDir(), "nwatch-desktop-transfer")
}

// clipOf 找到一条会话的剪贴板。
func (h *Hub) clipOf(id string) (*live, Clipboard, error) {
	item, err := h.Get(id)
	if err != nil {
		return nil, nil, err
	}
	if item.clip == nil {
		return nil, nil, ErrClipOff
	}
	return item, item.clip, nil
}

// BeginUpload 开一批上传，返回批次编号。
func (h *Hub) BeginUpload(sessionID string) (string, error) {
	if !h.opts.FileTransfer {
		return "", ErrTransferOff
	}
	item, clip, err := h.clipOf(sessionID)
	if err != nil {
		return "", err
	}
	if !clip.Ready() {
		return "", ErrClipNotReady
	}
	item.mu.Lock()
	defer item.mu.Unlock()
	if item.closed {
		return "", ErrNotFound
	}
	open := 0
	for _, up := range item.uploads {
		if !up.done {
			open++
		}
	}
	if open >= maxOpenBatches {
		return "", ErrUploadBusy
	}
	if item.dir == "" {
		item.dir = filepath.Join(h.transferBase(), item.id)
	}
	id := newID()
	dir := filepath.Join(item.dir, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if item.uploads == nil {
		item.uploads = map[string]*upload{}
	}
	item.stageLimit = h.maxUpload() * stagedFactor
	item.uploads[id] = &upload{id: id, dir: dir}
	item.touch = time.Now()
	return id, nil
}

func (s *live) pending(batch string) (*upload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	up := s.uploads[batch]
	if s.closed || up == nil || up.done {
		return nil, ErrUploadGone
	}
	s.touch = time.Now()
	return up, nil
}

// WriteUpload 往一批上传里写一段文件内容，返回这个文件现在的大小。dir 为真时只建文件夹。
func (h *Hub) WriteUpload(sessionID, batch, rel string, offset int64, dir bool, body io.Reader) (int64, error) {
	if !h.opts.FileTransfer {
		return 0, ErrTransferOff
	}
	item, err := h.Get(sessionID)
	if err != nil {
		return 0, err
	}
	up, err := item.pending(batch)
	if err != nil {
		return 0, err
	}
	clean, err := cleanWinPath(rel)
	if err != nil {
		return 0, err
	}
	full := filepath.Join(up.dir, filepath.FromSlash(clean))
	if dir {
		created, err := mkdirCount(up.dir, full)
		if err != nil {
			return 0, err
		}
		return 0, item.count(up, created)
	}
	created, err := mkdirCount(up.dir, filepath.Dir(full))
	if err != nil {
		return 0, err
	}
	var size int64
	info, statErr := os.Stat(full)
	switch {
	case statErr == nil && info.IsDir():
		return 0, ErrUploadPath
	case statErr == nil:
		size = info.Size()
	default:
		created++
	}
	if err := item.count(up, created); err != nil {
		return 0, err
	}
	if offset != size && offset != 0 {
		return size, ErrUploadOffset
	}
	flags := os.O_CREATE | os.O_WRONLY
	if offset == 0 {
		// 从头重写：这个文件原来占的暂存空间先还回去。
		flags |= os.O_TRUNC
		item.stage(up, -size)
	}
	file, err := os.OpenFile(full, flags, 0o600)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return 0, err
	}
	room := h.maxUpload() - offset
	tooBig := ErrUploadBig
	if spare := item.stage(up, 0); spare < room {
		room = spare
		tooBig = ErrUploadFull
	}
	if room < 0 {
		room = 0
	}
	n, err := io.Copy(file, io.LimitReader(body, room+1))
	if n > room {
		_ = file.Close()
		_ = os.Remove(full)
		item.stage(up, -offset)
		return 0, tooBig
	}
	item.stage(up, n)
	return offset + n, err
}

// stage 记下一批上传占了多少暂存空间，返回这条会话还能再放多少。
func (s *live) stage(up *upload, delta int64) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	up.bytes += delta
	if up.bytes < 0 {
		up.bytes = 0
	}
	s.staged += delta
	if s.staged < 0 {
		s.staged = 0
	}
	return s.stageLimit - s.staged
}

// mkdirCount 建好文件夹，并数出新建了几层。
func mkdirCount(root, dir string) (int, error) {
	created := 0
	for cur := dir; cur != root && strings.HasPrefix(cur, root); cur = filepath.Dir(cur) {
		info, err := os.Stat(cur)
		if err == nil {
			if !info.IsDir() {
				return 0, ErrUploadPath
			}
			break
		}
		created++
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	return created, nil
}

func (s *live) count(up *upload, added int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if up.entries+added > maxBatchFiles {
		return ErrUploadMany
	}
	up.entries += added
	return nil
}

// CancelUpload 丢掉一批还没放到剪贴板的上传。
func (h *Hub) CancelUpload(sessionID, batch string) {
	item, err := h.Get(sessionID)
	if err != nil {
		return
	}
	item.mu.Lock()
	up := item.uploads[batch]
	if up == nil || up.done {
		item.mu.Unlock()
		return
	}
	delete(item.uploads, batch)
	item.staged -= up.bytes
	if item.staged < 0 {
		item.staged = 0
	}
	item.mu.Unlock()
	_ = os.RemoveAll(up.dir)
}

// CommitUpload 把一批上传放到远程剪贴板。之后在 Windows 里粘贴就能拿到这些文件。
func (h *Hub) CommitUpload(sessionID, batch, owner string) (UploadResult, error) {
	if !h.opts.FileTransfer {
		return UploadResult{}, ErrTransferOff
	}
	item, clip, err := h.clipOf(sessionID)
	if err != nil {
		return UploadResult{}, err
	}
	up, err := item.pending(batch)
	if err != nil {
		return UploadResult{}, err
	}
	files, total, err := scanBatch(up.dir)
	if err != nil {
		return UploadResult{}, err
	}
	if len(files) == 0 {
		h.CancelUpload(sessionID, batch)
		return UploadResult{}, ErrUploadEmpty
	}
	item.mu.Lock()
	up.done = true
	item.mu.Unlock()
	release := func() {
		item.mu.Lock()
		if item.uploads[batch] == up {
			delete(item.uploads, batch)
			item.staged -= up.bytes
			if item.staged < 0 {
				item.staged = 0
			}
		}
		item.mu.Unlock()
		_ = os.RemoveAll(up.dir)
	}
	if err := clip.SetFiles(files, release); err != nil {
		return UploadResult{}, err
	}
	result := UploadResult{Count: len(files), Size: total}
	for _, f := range files {
		if !f.Dir {
			result.Files++
		}
	}
	slog.Info("远程桌面上传文件", "user", owner, "session", sessionID, "count", result.Count, "bytes", total, "first", files[0].Name)
	return result, nil
}

// listRemote 把远程复制的文件整理成页面上的清单，只列最上面一层。
func listRemote(seq uint32, files []ClipFile) RemoteList {
	list := RemoteList{Seq: seq, Items: []RemoteItem{}}
	tops := map[string]int{}
	for i, f := range files {
		if !f.Dir {
			list.Count++
			list.Size += f.Size
		}
		top := f.Name
		if j := strings.IndexByte(top, '\\'); j >= 0 {
			top = top[:j]
		}
		pos, seen := tops[top]
		if !seen {
			if len(list.Items) >= maxListedFiles {
				list.More = true
				continue
			}
			tops[top] = len(list.Items)
			list.Items = append(list.Items, RemoteItem{Index: i, Name: top, Dir: f.Dir || top != f.Name})
			pos = len(list.Items) - 1
		}
		if !f.Dir {
			list.Items[pos].Size += f.Size
		}
	}
	return list
}

func (s *live) onClip(ev ClipEvent) {
	var msg []byte
	switch ev.Kind {
	case "text":
		if !s.clipText {
			return
		}
		msg, _ = json.Marshal(map[string]any{"type": "clip", "text": ev.Text})
		s.setFilesMsg(nil)
		s.queue(clearFilesMsg(ev.Seq))
	case "files":
		if !s.clipFiles {
			return
		}
		list := listRemote(ev.Seq, ev.Files)
		msg, _ = json.Marshal(map[string]any{"type": "files", "seq": list.Seq, "count": list.Count, "size": list.Size, "items": list.Items, "more": list.More})
		s.setFilesMsg(msg)
	default:
		msg = clearFilesMsg(ev.Seq)
		s.setFilesMsg(nil)
	}
	s.queue(msg)
}

func clearFilesMsg(seq uint32) []byte {
	msg, _ := json.Marshal(map[string]any{"type": "files", "seq": seq, "count": 0, "size": 0, "items": []RemoteItem{}})
	return msg
}

func (s *live) setFilesMsg(msg []byte) {
	s.mu.Lock()
	s.filesMsg = msg
	s.mu.Unlock()
}

// queue 把一条给页面的消息排进队里。页面没接上时只留最近的几条。
func (s *live) queue(msg []byte) {
	if len(msg) == 0 || s.events == nil {
		return
	}
	for i := 0; i < 2; i++ {
		select {
		case s.events <- msg:
			return
		default:
			select {
			case <-s.events:
			default:
			}
		}
	}
}

// Download 是一次从远程电脑取文件的下载。
type Download struct {
	Name   string
	Size   int64
	Single bool
	remote RemoteFiles
	picks  []int
	sess   *live
	chunk  int
}

// OpenDownload 准备下载远程电脑复制的文件。index 小于 0 时下载全部，否则只下载清单里的那一项。
func (h *Hub) OpenDownload(sessionID string, index int) (*Download, error) {
	if !h.opts.FileTransfer {
		return nil, ErrTransferOff
	}
	item, clip, err := h.clipOf(sessionID)
	if err != nil {
		return nil, err
	}
	remote, err := clip.OpenRemote()
	if err != nil {
		return nil, err
	}
	files := remote.Files()
	d := &Download{remote: remote, sess: item, Name: downloadZipName}
	tops := map[string]bool{}
	for i, f := range files {
		if !safeRemoteName(f.Name) {
			continue
		}
		if index >= 0 {
			if index >= len(files) {
				continue
			}
			root := files[index].Name
			if j := strings.IndexByte(root, '\\'); j >= 0 {
				root = root[:j]
			}
			if f.Name != root && !strings.HasPrefix(f.Name, root+`\`) {
				continue
			}
		}
		top := f.Name
		if j := strings.IndexByte(top, '\\'); j >= 0 {
			top = top[:j]
		}
		tops[top] = true
		d.picks = append(d.picks, i)
	}
	if len(d.picks) == 0 {
		remote.Close()
		return nil, ErrClipNoFiles
	}
	if len(d.picks) == 1 && !files[d.picks[0]].Dir {
		f := files[d.picks[0]]
		d.Single = true
		d.Size = f.Size
		d.Name = f.Name
		if j := strings.LastIndexByte(d.Name, '\\'); j >= 0 {
			d.Name = d.Name[j+1:]
		}
	} else if len(tops) == 1 {
		for top := range tops {
			d.Name = top + ".zip"
		}
	}
	return d, nil
}

// safeRemoteName 只接受不会跑到目录外面的相对路径。
func safeRemoteName(name string) bool {
	if name == "" || strings.ContainsAny(name, "/:") {
		return false
	}
	for _, seg := range strings.Split(name, `\`) {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func (d *Download) Close() {
	if d != nil && d.remote != nil {
		d.remote.Close()
	}
}

// Count 返回这次下载里的文件数，不含文件夹。
func (d *Download) Count() int {
	n := 0
	files := d.remote.Files()
	for _, i := range d.picks {
		if !files[i].Dir {
			n++
		}
	}
	return n
}

// WriteTo 把文件内容写出去。一个文件时原样写，多个文件或文件夹时写成 zip。
func (d *Download) WriteTo(ctx context.Context, w io.Writer) error {
	files := d.remote.Files()
	if d.Single {
		return d.copyFile(ctx, w, d.picks[0], files[d.picks[0]].Size)
	}
	zw := zip.NewWriter(w)
	for _, i := range d.picks {
		f := files[i]
		name := strings.ReplaceAll(f.Name, `\`, "/")
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if !f.ModTime.IsZero() {
			header.Modified = f.ModTime
		}
		if f.Dir {
			header.Name += "/"
			header.Method = zip.Store
			if _, err := zw.CreateHeader(header); err != nil {
				return err
			}
			continue
		}
		part, err := zw.CreateHeader(header)
		if err != nil {
			return err
		}
		if err := d.copyFile(ctx, part, i, f.Size); err != nil {
			return err
		}
	}
	return zw.Close()
}

func (d *Download) copyFile(ctx context.Context, w io.Writer, index int, size int64) error {
	if d.chunk <= 0 {
		d.chunk = remoteChunk
	}
	var offset int64
	for offset < size {
		want := d.chunk
		if left := size - offset; left < int64(want) {
			want = int(left)
		}
		data, err := d.remote.Read(ctx, index, offset, want)
		if errors.Is(err, ErrClipChanged) && want > remoteChunkSmall {
			// 有的远程电脑不肯一次给这么多，改成小段再试，后面也都用小段。
			d.chunk = remoteChunkSmall
			continue
		}
		if err != nil {
			return err
		}
		if len(data) == 0 {
			return io.ErrUnexpectedEOF
		}
		if int64(len(data)) > size-offset {
			data = data[:size-offset]
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
		offset += int64(len(data))
		if d.sess != nil {
			d.sess.touchNow()
		}
	}
	return nil
}

func (s *live) touchNow() {
	s.mu.Lock()
	s.touch = time.Now()
	s.mu.Unlock()
}
