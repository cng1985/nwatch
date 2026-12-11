package remote

import (
	"errors"
	"strings"
)

var (
	ErrDisabled    = errors.New("远程终端已关闭")
	ErrNotFound    = errors.New("记录不存在")
	ErrBusy        = errors.New("远程会话已满")
	ErrNeedConfirm = errors.New("需要确认主机密钥")
	ErrBadPath     = errors.New("路径不合法")
	ErrNoSFTP      = errors.New("这台主机没有打开 SFTP")
	ErrShellBusy   = errors.New("终端已经打开")
	ErrProtected   = errors.New("不能删除根目录")
	ErrExists      = errors.New("已存在同名文件或文件夹")
	ErrIsDir       = errors.New("这是文件夹")
	ErrTooLarge    = errors.New("上传内容超过大小限制")
	ErrOffset      = errors.New("上传位置不一致")
)

func needConfirm(err error) bool {
	return err != nil && (errors.Is(err, ErrNeedConfirm) || strings.Contains(err.Error(), ErrNeedConfirm.Error()))
}
