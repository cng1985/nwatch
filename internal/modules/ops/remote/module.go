package remote

import (
	"github.com/cng1985/nwatch/internal/platform/auth"
	"github.com/cng1985/nwatch/internal/platform/config"
	"github.com/cng1985/nwatch/internal/platform/routing"
	"go.uber.org/fx"
)

// Module 注册远程 SSH 终端、登录证书和远程文件夹。
var Module = fx.Module("remote",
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
	maxUpload := int64(256) << 20
	if cfg != nil {
		opts.Enabled = cfg.Remote.Enabled
		opts.IdleTimeout = cfg.Remote.IdleTimeout
		opts.MaxLifetime = cfg.Remote.MaxLifetime
		opts.MaxSessions = cfg.Remote.MaxSessions
		if cfg.Files.MaxUploadMB > 0 {
			maxUpload = int64(cfg.Files.MaxUploadMB) << 20
		}
	}
	opts.MaxUpload = maxUpload
	return NewHub(opts, repo, secret), nil
}
