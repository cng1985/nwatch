// Package server 提供唯一 Gin 引擎、中间件装配与 HTTP 生命周期。
// server 不导入业务 Controller。业务路由由各叶子模块的包级 RegisterRoutes
// 通过 fx.Invoke 注册到平台提供的公开/认证路由组。
package server

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/cng1985/nwatch/internal/platform/auth"
	"github.com/cng1985/nwatch/internal/platform/config"
	"github.com/cng1985/nwatch/internal/platform/middleware"
	"github.com/cng1985/nwatch/internal/platform/routing"
	"github.com/gin-gonic/gin"
	"go.uber.org/fx"
	"gorm.io/gorm"
)

// HealthCheck 是参与就绪检查的组件报告。
type HealthCheck struct {
	Name string
	Up   bool
}

// Reporter 由后台组件实现，向健康端点报告自身状态。
type Reporter interface {
	HealthReport() HealthCheck
}

// Params 是 HTTP 生命周期所需的依赖。业务路由不在这里汇集。
type Params struct {
	fx.In
	Cfg       *config.Config
	DB        *gorm.DB
	Engine    *gin.Engine
	Reporters []Reporter `group:"health"`
}

// Server 在生命周期内监听、排空与关闭。
type Server struct {
	cfg       *config.Config
	db        *gorm.DB
	reporters []Reporter
	engine    *gin.Engine
	http      *http.Server
	started   time.Time
}

// NewEngine 创建唯一 Gin 引擎，并提供已带 /api 前缀的公开路由组与认证路由组。
// 只装配中间件和路由组，不启动监听，也不导入业务 Controller。
func NewEngine(cfg *config.Config, tokens *auth.Service) (*gin.Engine, routing.PublicRoutes, routing.AuthedRoutes) {
	gin.SetMode(gin.ReleaseMode)
	engine := gin.New()
	// 信任代理为空时不信任任何代理，ClientIP 使用真实连接地址。
	_ = engine.SetTrustedProxies(cfg.Server.TrustedProxies)
	engine.Use(middleware.Recovery(), middleware.RequestID(), middleware.MaxBody(cfg.Server.MaxBodyBytes))
	api := engine.Group("/api")
	public := api.Group("")
	authed := api.Group("")
	authed.Use(middleware.RequireAuth(tokens))
	return engine, routing.PublicRoutes{RouterGroup: public}, routing.AuthedRoutes{RouterGroup: authed}
}

// NewServer 注册健康端点并管理 HTTP 生命周期。业务路由在此之前由 fx.Invoke 注册。
func NewServer(p Params, lc fx.Lifecycle) *Server {
	s := &Server{
		cfg:       p.Cfg,
		db:        p.DB,
		reporters: p.Reporters,
		engine:    p.Engine,
		started:   time.Now(),
	}
	s.engine.GET("/health/live", s.healthLive)
	s.engine.GET("/health/ready", s.healthReady)
	s.engine.GET("/health", s.healthDetail)
	s.engine.GET("/version", s.version)
	s.http = &http.Server{
		Addr:              p.Cfg.Addr(),
		Handler:           s.engine,
		ReadHeaderTimeout: p.Cfg.Server.ReadHeaderTimeout,
		IdleTimeout:       p.Cfg.Server.IdleTimeout,
		MaxHeaderBytes:    p.Cfg.Server.MaxHeaderBytes,
	}
	if lc != nil {
		lc.Append(fx.Hook{
			OnStart: func(context.Context) error {
				return s.start()
			},
			OnStop: func(ctx context.Context) error {
				return s.shutdown(ctx)
			},
		})
	}
	return s
}

// Engine 暴露引擎给静态资源注册等装配方。
func (s *Server) Engine() *gin.Engine { return s.engine }

func (s *Server) start() error {
	// 先创建监听器，端口占用同步报错，再启动 Serve。
	listener, err := net.Listen("tcp", s.http.Addr)
	if err != nil {
		return fmt.Errorf("监听 %s: %w", s.http.Addr, err)
	}
	slog.Info("HTTP 服务已启动", "addr", listener.Addr().String())
	go func() {
		if err := s.http.Serve(listener); err != nil && err != http.ErrServerClosed {
			slog.Error("HTTP 服务异常", "err", err.Error())
		}
	}()
	return nil
}

func (s *Server) shutdown(ctx context.Context) error {
	slog.Info("停止接收 HTTP 请求")
	shutdownCtx, cancel := context.WithTimeout(ctx, s.cfg.Server.ShutdownTimeout)
	defer cancel()
	return s.http.Shutdown(shutdownCtx)
}
