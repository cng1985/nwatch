package download

import (
	"path/filepath"

	"github.com/cng1985/nwatch/internal/platform/config"
	"github.com/cng1985/nwatch/internal/platform/routing"
	"go.uber.org/fx"
)

// Module 注册离线下载。
var Module = fx.Module("download",
	fx.Provide(
		newEngine,
		NewRepository,
		NewResource,
		fx.Annotate(NewController, fx.As(new(routing.Registrar)), fx.ResultTags(`group:"registrars"`)),
	),
	fx.Invoke(func(*Engine) {}),
)

func newEngine(cfg *config.Config, repo *Repository, lc fx.Lifecycle) *Engine {
	opts := Options{Enabled: true, MaxConcurrent: 3, MaxBytes: 20 << 30, Torrent: true}
	if cfg != nil {
		opts.Enabled = cfg.Download.Enabled
		opts.Torrent = cfg.Download.Torrent
		opts.MaxConcurrent = cfg.Download.MaxConcurrent
		if cfg.Download.MaxFileMB > 0 {
			opts.MaxBytes = int64(cfg.Download.MaxFileMB) << 20
		}
		if cfg.Download.Dir != "" {
			opts.Dir = cfg.Download.Dir
		} else if cfg.App.DataDir != "" {
			opts.Dir = filepath.Join(cfg.App.DataDir, "downloads")
		}
	}
	return NewEngine(opts, repo, lc)
}
