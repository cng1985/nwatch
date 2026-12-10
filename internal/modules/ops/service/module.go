package service

import (
	"github.com/cng1985/nwatch/internal/platform/config"
	"go.uber.org/fx"
)

// Module 注册系统服务控制业务。
var Module = fx.Module("service",
	fx.Provide(
		newManager,
		NewResource,
		NewController,
	),
	fx.Invoke(RegisterRoutes),
)

func newManager(cfg *config.Config) *Manager {
	return New(cfg.Service.Enabled)
}
