package desktop

import "errors"

var (
	ErrDisabled   = errors.New("远程桌面已关闭")
	ErrNotFound   = errors.New("记录不存在")
	ErrBusy       = errors.New("远程桌面会话已满")
	ErrTimeout    = errors.New("连接超时")
	ErrBadLogin   = errors.New("登录失败，请检查账号和密码")
	ErrNoPassword = errors.New("请输入密码")
	ErrSecret     = errors.New("读取登录密码失败")
	errClosed     = errors.New("远程桌面已断开")
)
