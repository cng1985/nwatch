package download

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/fx"
)

const maxTasks = 200

// Options 是离线下载的运行参数。
type Options struct {
	Enabled       bool
	Dir           string
	MaxConcurrent int
	MaxBytes      int64
	Torrent       bool
}

// Engine 在后台执行下载，并把进度写回数据库。
type Engine struct {
	opts    Options
	root    string
	repo    *Repository
	torrent *torrentRunner

	mu       sync.Mutex
	tasks    map[uint]*Task
	runs     map[uint]*runState
	stopping bool

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

type runState struct {
	cancel   context.CancelFunc
	pausing  bool
	dropping bool
	lastDone int64
	lastAt   time.Time
}

func NewEngine(opts Options, repo *Repository, lc fx.Lifecycle) *Engine {
	if opts.MaxConcurrent <= 0 {
		opts.MaxConcurrent = 3
	}
	if opts.MaxConcurrent > 8 {
		opts.MaxConcurrent = 8
	}
	root := opts.Dir
	if root == "" {
		root = "downloads"
	}
	ctx, cancel := context.WithCancel(context.Background())
	e := &Engine{
		opts:    opts,
		root:    root,
		repo:    repo,
		torrent: &torrentRunner{dir: root},
		tasks:   map[uint]*Task{},
		runs:    map[uint]*runState{},
		ctx:     ctx,
		cancel:  cancel,
	}
	if lc != nil {
		lc.Append(fx.Hook{
			OnStart: func(context.Context) error {
				e.Start()
				return nil
			},
			OnStop: func(context.Context) error {
				e.Stop()
				return nil
			},
		})
	}
	return e
}

func (e *Engine) Start() {
	if err := os.MkdirAll(e.root, 0o755); err != nil {
		slog.Warn("创建下载目录失败", "dir", e.root, "err", err.Error())
	}
	items, err := e.repo.All()
	if err != nil {
		slog.Warn("读取下载任务失败", "err", err.Error())
		return
	}
	e.mu.Lock()
	for i := range items {
		task := items[i]
		if task.Status == StatusDownloading {
			task.Status = StatusQueued
		}
		copied := task
		e.tasks[task.ID] = &copied
	}
	e.mu.Unlock()
	go e.loop()
	slog.Info("离线下载已启动", "dir", e.root, "tasks", len(items), "torrent", e.opts.Torrent)
}

func (e *Engine) Stop() {
	e.mu.Lock()
	e.stopping = true
	for _, run := range e.runs {
		run.cancel()
	}
	e.mu.Unlock()
	e.cancel()
	e.wg.Wait()
	e.torrent.Close()
}

func (e *Engine) loop() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	e.schedule()
	for {
		select {
		case <-e.ctx.Done():
			return
		case <-ticker.C:
			e.flushSpeeds()
			e.schedule()
		}
	}
}

// Info 返回页面需要的开关和保存目录。
func (e *Engine) Info() (bool, string, bool) {
	return e.opts.Enabled, e.root, e.opts.Torrent
}

// List 返回全部任务，新的在前。
func (e *Engine) List() []Task {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]Task, 0, len(e.tasks))
	for _, task := range e.tasks {
		copied := *task
		copied.fillView()
		out = append(out, copied)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out
}

// Add 添加一个链接任务。
func (e *Engine) Add(source, name, user string) (*Task, error) {
	if !e.opts.Enabled {
		return nil, errDisabled
	}
	scheme, err := classify(source)
	if err != nil {
		return nil, err
	}
	if (scheme == SchemeMagnet || scheme == SchemeFile) && !e.opts.Torrent {
		return nil, errTorrent
	}
	e.mu.Lock()
	if len(e.tasks) >= maxTasks {
		e.mu.Unlock()
		return nil, errTooMany
	}
	e.mu.Unlock()
	custom := strings.TrimSpace(name) != ""
	display := safeFileName(name)
	if !custom {
		display = nameFromURL(source)
		if display == "" {
			display = "下载"
		}
	}
	task := &Task{
		Name:       display,
		CustomName: custom,
		Source:     strings.TrimSpace(source),
		Scheme:     scheme,
		Status:     StatusQueued,
		CreatedBy:  user,
	}
	if err := e.repo.Create(task); err != nil {
		return nil, err
	}
	e.mu.Lock()
	e.tasks[task.ID] = task
	e.mu.Unlock()
	go e.schedule()
	task.fillView()
	slog.Info("添加下载任务", "user", user, "id", task.ID, "scheme", scheme)
	return task, nil
}

// AddTorrent 保存上传的种子并加入队列。
func (e *Engine) AddTorrent(name, user string, data []byte) (*Task, error) {
	if !e.opts.Enabled {
		return nil, errDisabled
	}
	if !e.opts.Torrent {
		return nil, errTorrent
	}
	if len(data) == 0 || data[0] != 'd' || len(data) > 8<<20 {
		return nil, errBadFile
	}
	e.mu.Lock()
	if len(e.tasks) >= maxTasks {
		e.mu.Unlock()
		return nil, errTooMany
	}
	e.mu.Unlock()
	custom := strings.TrimSpace(name) != ""
	display := "种子"
	if custom {
		display = safeFileName(name)
	}
	task := &Task{
		Name:       display,
		CustomName: custom,
		Source:     "torrent",
		Scheme:     SchemeFile,
		Status:     StatusQueued,
		CreatedBy:  user,
	}
	if err := e.repo.Create(task); err != nil {
		return nil, err
	}
	meta := filepath.Join(e.root, "meta", strconv.FormatUint(uint64(task.ID), 10)+".torrent")
	if err := os.MkdirAll(filepath.Dir(meta), 0o755); err != nil {
		_ = e.repo.Delete(task.ID)
		return nil, err
	}
	if err := os.WriteFile(meta, data, 0o644); err != nil {
		_ = e.repo.Delete(task.ID)
		return nil, err
	}
	task.MetaPath = meta
	if err := e.repo.Save(task); err != nil {
		return nil, err
	}
	e.mu.Lock()
	e.tasks[task.ID] = task
	e.mu.Unlock()
	go e.schedule()
	task.fillView()
	slog.Info("添加种子任务", "user", user, "id", task.ID)
	return task, nil
}

// Pause 暂停排队中或下载中的任务。
func (e *Engine) Pause(id uint) error {
	e.mu.Lock()
	task := e.tasks[id]
	if task == nil {
		e.mu.Unlock()
		return errNotFound
	}
	if task.Status == StatusPaused || task.Status == StatusCompleted {
		e.mu.Unlock()
		return nil
	}
	if task.Status == StatusQueued || task.Status == StatusFailed {
		task.Status = StatusPaused
		task.Error = ""
		copied := *task
		e.mu.Unlock()
		return e.repo.Save(&copied)
	}
	run := e.runs[id]
	if run != nil {
		run.pausing = true
		run.cancel()
	} else {
		task.Status = StatusPaused
	}
	copied := *task
	e.mu.Unlock()
	if run == nil {
		return e.repo.Save(&copied)
	}
	return nil
}

// Resume 继续暂停或失败的任务。
func (e *Engine) Resume(id uint) error {
	if !e.opts.Enabled {
		return errDisabled
	}
	e.mu.Lock()
	task := e.tasks[id]
	if task == nil {
		e.mu.Unlock()
		return errNotFound
	}
	if task.Status != StatusPaused && task.Status != StatusFailed {
		e.mu.Unlock()
		return errState
	}
	task.Status = StatusQueued
	task.Error = ""
	copied := *task
	e.mu.Unlock()
	if err := e.repo.Save(&copied); err != nil {
		return err
	}
	go e.schedule()
	return nil
}

// Delete 删除任务。removeFiles 为真时一并删除已下载的文件。
func (e *Engine) Delete(id uint, removeFiles bool) error {
	e.mu.Lock()
	task := e.tasks[id]
	if task == nil {
		e.mu.Unlock()
		return errNotFound
	}
	run := e.runs[id]
	if run != nil {
		run.dropping = true
		run.cancel()
	}
	copied := *task
	delete(e.tasks, id)
	e.mu.Unlock()
	if err := e.repo.Delete(id); err != nil {
		return err
	}
	if removeFiles {
		e.removeFiles(&copied)
	}
	slog.Info("删除下载任务", "id", id)
	return nil
}

func (e *Engine) start(id uint) {
	e.mu.Lock()
	task := e.tasks[id]
	if task == nil || task.Status != StatusQueued || e.stopping {
		e.mu.Unlock()
		return
	}
	if _, ok := e.runs[id]; ok {
		e.mu.Unlock()
		return
	}
	task.Status = StatusDownloading
	task.Error = ""
	ctx, cancel := context.WithCancel(e.ctx)
	e.runs[id] = &runState{cancel: cancel, lastDone: task.Done, lastAt: time.Now()}
	copied := *task
	e.mu.Unlock()
	_ = e.repo.Save(&copied)
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		err := e.execute(ctx, &copied)
		e.finish(id, err)
		e.schedule()
	}()
}

func (e *Engine) execute(ctx context.Context, task *Task) error {
	switch task.Scheme {
	case SchemeHTTP, SchemeHTTPS:
		return e.runPart(ctx, task, fetchHTTP)
	case SchemeFTP, SchemeFTPS:
		return e.runPart(ctx, task, fetchFTP)
	case SchemeMagnet, SchemeFile:
		if !e.opts.Torrent {
			return errTorrent
		}
		return e.runTorrent(ctx, task)
	default:
		return errBadURL
	}
}

func (e *Engine) runPart(ctx context.Context, task *Task, fetch func(context.Context, string, string, int64, func(int64, int64)) (string, int64, error)) error {
	part := filepath.Join(e.root, "partial", strconv.FormatUint(uint64(task.ID), 10)+".part")
	name, done, err := fetch(ctx, task.Source, part, e.opts.MaxBytes, func(got, total int64) {
		e.setProgress(task.ID, got, total, "")
	})
	if err != nil {
		return err
	}
	finalName := name
	if task.CustomName {
		finalName = task.Name
	}
	final := e.uniquePath(safeFileName(finalName))
	if err := os.Rename(part, final); err != nil {
		return err
	}
	e.setDone(task.ID, final, done)
	return nil
}

func (e *Engine) runTorrent(ctx context.Context, task *Task) error {
	dir := filepath.Join(e.root, "torrents", strconv.FormatUint(uint64(task.ID), 10))
	err := e.torrent.Download(ctx, task.Source, task.MetaPath, dir, e.opts.MaxBytes, func(done, total int64, name string) {
		label := ""
		if !task.CustomName && name != "" {
			label = name
		}
		e.setProgress(task.ID, done, total, label)
	})
	if err != nil {
		return err
	}
	e.mu.Lock()
	current := e.tasks[task.ID]
	done := int64(0)
	if current != nil {
		done = current.Done
		if current.Size > 0 {
			done = current.Size
		}
	}
	e.mu.Unlock()
	e.setDone(task.ID, dir, done)
	return nil
}

func (e *Engine) finish(id uint, err error) {
	e.mu.Lock()
	run := e.runs[id]
	delete(e.runs, id)
	task := e.tasks[id]
	stopping := e.stopping
	pausing := run != nil && run.pausing
	dropping := run != nil && run.dropping
	e.mu.Unlock()
	if task == nil || dropping {
		return
	}
	now := time.Now()
	switch {
	case err == nil:
		task.Status = StatusCompleted
		task.Speed = 0
		task.Error = ""
		task.FinishedAt = &now
		if task.Size > 0 {
			task.Done = task.Size
		}
		slog.Info("下载完成", "id", id, "name", task.Name)
	case pausing:
		task.Status = StatusPaused
		task.Speed = 0
		task.Error = ""
	case stopping:
		task.Status = StatusQueued
		task.Speed = 0
	default:
		task.Status = StatusFailed
		task.Speed = 0
		task.Error = publicError(err)
		slog.Info("下载失败", "id", id, "err", task.Error)
	}
	_ = e.repo.Save(task)
}

func (e *Engine) schedule() {
	e.mu.Lock()
	if e.stopping || !e.opts.Enabled {
		e.mu.Unlock()
		return
	}
	active := 0
	var next uint
	found := false
	for _, task := range e.tasks {
		if task.Status == StatusDownloading {
			active++
		}
	}
	if active < e.opts.MaxConcurrent {
		for _, task := range e.tasks {
			if task.Status == StatusQueued && (!found || task.ID < next) {
				next = task.ID
				found = true
			}
		}
	}
	e.mu.Unlock()
	if found {
		e.start(next)
	}
}

func (e *Engine) flushSpeeds() {
	type snap struct {
		id         uint
		done, size int64
	}
	e.mu.Lock()
	now := time.Now()
	snaps := make([]snap, 0, len(e.runs))
	for id, run := range e.runs {
		task := e.tasks[id]
		if task == nil || task.Status != StatusDownloading {
			continue
		}
		dt := now.Sub(run.lastAt).Seconds()
		if dt > 0 {
			task.Speed = int64(float64(task.Done-run.lastDone) / dt)
			if task.Speed < 0 {
				task.Speed = 0
			}
		}
		run.lastDone = task.Done
		run.lastAt = now
		snaps = append(snaps, snap{id: id, done: task.Done, size: task.Size})
	}
	e.mu.Unlock()
	for _, item := range snaps {
		_ = e.repo.UpdateProgress(item.id, item.done, item.size)
	}
}

func (e *Engine) setProgress(id uint, done, total int64, name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	task := e.tasks[id]
	if task == nil {
		return
	}
	task.Done = done
	if total > 0 {
		task.Size = total
	}
	if name != "" && !task.CustomName {
		task.Name = safeFileName(name)
	}
}

func (e *Engine) setDone(id uint, path string, done int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	task := e.tasks[id]
	if task == nil {
		return
	}
	task.SavePath = path
	task.Done = done
	if task.Size <= 0 {
		task.Size = done
	}
}

func (e *Engine) uniquePath(name string) string {
	name = safeFileName(name)
	dest := filepath.Join(e.root, name)
	if _, err := os.Stat(dest); os.IsNotExist(err) {
		return dest
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 2; i < 1000; i++ {
		cand := filepath.Join(e.root, stem+" ("+strconv.Itoa(i)+")"+ext)
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return filepath.Join(e.root, stem+"-"+strconv.FormatInt(time.Now().Unix(), 10)+ext)
}

func (e *Engine) removeFiles(task *Task) {
	for _, path := range []string{task.SavePath, task.MetaPath, filepath.Join(e.root, "partial", strconv.FormatUint(uint64(task.ID), 10)+".part"), filepath.Join(e.root, "torrents", strconv.FormatUint(uint64(task.ID), 10))} {
		if path == "" || !e.insideRoot(path) {
			continue
		}
		_ = os.RemoveAll(path)
	}
}

func (e *Engine) insideRoot(path string) bool {
	root := filepath.Clean(e.root)
	path = filepath.Clean(path)
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}
