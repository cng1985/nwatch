package desktop

import (
	"path/filepath"

	"github.com/cng1985/nwatch/internal/platform/auth"
	"github.com/cng1985/nwatch/internal/platform/config"
	"github.com/cng1985/nwatch/internal/platform/routing"
	"go.uber.org/fx"
)

// Module 注册 Windows 远程桌面：保存的主机和已经打开的 RDP 会话。
var Module = fx.Module("desktop",
	fx.Provide(
		newHub,
		NewRepository,
		NewResource,
		fx.Annotate(NewController, fx.As(new(routing.Registrar)), fx.ResultTags(`group:"registrars"`)),
	),
	fx.Invoke(func(*Hub) {}),
)

func newHub(cfg *config.Config, repo *Repository, _ *auth.Service) (*Hub, error) {
	secret, err := readSecret(cfg)
	if err != nil {
		return nil, err
	}
	opts := Options{Enabled: true}
	if cfg != nil {
		opts.Enabled = cfg.Desktop.Enabled
		opts.IdleTimeout = cfg.Desktop.IdleTimeout
		opts.MaxLifetime = cfg.Desktop.MaxLifetime
		opts.MaxSessions = cfg.Desktop.MaxSessions
		opts.Clipboard = cfg.Desktop.Clipboard
		opts.FileTransfer = cfg.Desktop.FileTransfer
		opts.MaxUpload = int64(cfg.Files.MaxUploadMB) << 20
		if cfg.App.DataDir != "" {
			opts.TransferDir = filepath.Join(cfg.App.DataDir, "desktop-transfer")
		}
	}
	return NewHub(opts, repo, secret), nil
}
