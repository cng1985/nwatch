package backup

import (
	"go.uber.org/fx"
)

// Module 注册备份与配置导入导出业务。
var Module = fx.Module("backup",
	fx.Provide(
		NewResource,
		NewController,
	),
	fx.Invoke(RegisterRoutes),
)
