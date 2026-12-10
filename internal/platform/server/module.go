package server

import "go.uber.org/fx"

// Module 提供唯一 Gin 引擎、公开/认证路由组与 HTTP 生命周期。
// 引擎由 NewEngine 提供，供静态资源和业务 RegisterRoutes 使用。
var Module = fx.Module("server",
	fx.Provide(NewEngine, NewServer),
	fx.Invoke(func(*Server) {}),
)
