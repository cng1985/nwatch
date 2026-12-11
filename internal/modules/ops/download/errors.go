package download

import "errors"

var (
	errDisabled = errors.New("离线下载已关闭")
	errBadURL   = errors.New("只支持 http、https、ftp、ftps 和磁力链接")
	errTorrent  = errors.New("种子下载已关闭")
	errTooMany  = errors.New("下载任务过多")
	errNotFound = errors.New("任务不存在")
	errState    = errors.New("当前状态不能这样操作")
	errTooLarge = errors.New("文件超过大小限制")
	errStall    = errors.New("下载长时间没有数据")
	errBadFile  = errors.New("种子文件不正确")
)

func publicError(err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, errDisabled), errors.Is(err, errBadURL), errors.Is(err, errTorrent),
		errors.Is(err, errTooMany), errors.Is(err, errNotFound), errors.Is(err, errState),
		errors.Is(err, errTooLarge), errors.Is(err, errStall), errors.Is(err, errBadFile):
		return err.Error()
	default:
		msg := err.Error()
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return msg
	}
}
