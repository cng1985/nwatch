package access

import (
	"go.uber.org/fx"
)

// Module 注册登录会话与用户角色管理业务。
var Module = fx.Module("access",
	fx.Provide(
		NewResource,
		NewController,
	),
	fx.Invoke(RegisterRoutes),
)
