package cronjob

import (
	"github.com/cng1985/nwatch/internal/platform/config"
	"github.com/cng1985/nwatch/internal/platform/settings"
	"go.uber.org/fx"
	"gorm.io/gorm"
)

// Module 提供定时任务调度，并注册定时任务业务路由。
var Module = fx.Module("cronjob",
	fx.Provide(
		newRunner,
		NewRepository,
		NewResource,
		NewController,
	),
	fx.Invoke(RegisterRoutes),
	fx.Invoke(func(*Runner) {}),
)

func newRunner(cfg *config.Config, db *gorm.DB, store *settings.Store, lc fx.Lifecycle) *Runner {
	return New(db, store, cfg.Scheduler.ScanInterval, lc)
}
