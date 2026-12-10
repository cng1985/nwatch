// Package routing 定义公共路由注册契约。
// server 不导入业务 Controller。公开路由与认证路由由平台构造后注入，
// 叶子模块用包级 RegisterRoutes 注册，并在 module.go 里 fx.Invoke。
package routing

import "github.com/gin-gonic/gin"

// PublicRoutes 是无需登录的 /api 路由组。
type PublicRoutes struct {
	*gin.RouterGroup
}

// AuthedRoutes 是已装配认证中间件的 /api 路由组。
// 路由级权限仍由各模块在注册时附加。
type AuthedRoutes struct {
	*gin.RouterGroup
}
