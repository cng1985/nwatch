package download

import (
	"context"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
)

// torrentRunner 用内置客户端下载磁力链接或种子文件。完成后停止做种。
type torrentRunner struct {
	mu  sync.Mutex
	cl  *torrent.Client
	dir string
}

func (r *torrentRunner) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cl != nil {
		r.cl.Close()
		r.cl = nil
	}
}

func (r *torrentRunner) client() (*torrent.Client, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cl != nil {
		return r.cl, nil
	}
	cfg := torrent.NewDefaultClientConfig()
	cfg.DataDir = r.dir
	cfg.ListenPort = 0
	cfg.NoDefaultPortForwarding = true
	cfg.Seed = false
	cl, err := torrent.NewClient(cfg)
	if err != nil {
		return nil, err
	}
	r.cl = cl
	return cl, nil
}

func (r *torrentRunner) Download(ctx context.Context, source, metaPath, dataDir string, max int64, onBytes func(done, total int64, name string)) error {
	cl, err := r.client()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	var spec *torrent.TorrentSpec
	if strings.HasPrefix(strings.ToLower(source), "magnet:") {
		spec, err = torrent.TorrentSpecFromMagnetUri(source)
	} else {
		mi, loadErr := metainfo.LoadFromFile(metaPath)
		if loadErr != nil {
			return errBadFile
		}
		spec, err = torrent.TorrentSpecFromMetaInfoErr(mi)
	}
	if err != nil || spec == nil {
		if err == nil {
			err = errBadFile
		}
		return err
	}
	spec.Storage = storage.NewFile(dataDir)
	t, _, err := cl.AddTorrentSpec(spec)
	if err != nil {
		return err
	}
	defer t.Drop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.GotInfo():
	case <-time.After(2 * time.Minute):
		return errStall
	}
	if max > 0 && t.Length() > max {
		return errTooLarge
	}
	if onBytes != nil {
		onBytes(t.BytesCompleted(), t.Length(), t.Name())
	}
	t.DownloadAll()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		done, total := t.BytesCompleted(), t.Length()
		if onBytes != nil {
			onBytes(done, total, t.Name())
		}
		if total > 0 && done >= total {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
