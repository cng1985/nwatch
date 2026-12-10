package docker

import (
	"github.com/cng1985/nwatch/internal/platform/config"
	"go.uber.org/fx"
)

// Module 注册 Docker 控制业务。
var Module = fx.Module("docker",
	fx.Provide(
		newManager,
		NewResource,
		NewController,
	),
	fx.Invoke(RegisterRoutes),
)

func newManager(cfg *config.Config) *Manager {
	return New(cfg.Docker.Enabled)
}
