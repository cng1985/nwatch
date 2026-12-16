package access

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cng1985/nwatch/internal/platform/errors"
	"github.com/cng1985/nwatch/internal/platform/response"
)

// LoginLog 是一次登录尝试。密码不会写入。
type LoginLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Username  string    `gorm:"size:64;index" json:"username"`
	IP        string    `gorm:"size:64;index" json:"ip"`
	UserAgent string    `gorm:"size:256" json:"userAgent"`
	Success   bool      `gorm:"index" json:"success"`
	Message   string    `gorm:"size:200" json:"message"`
	CreatedAt time.Time `gorm:"index" json:"createdAt"`
}

func (LoginLog) TableName() string { return "login_logs" }

// LoginLogSimple 是登录日志列表行。
type LoginLogSimple = LoginLog

func (r *Resource) recordLogin(ctx context.Context, username, ip, agent string, success bool, message string) {
	if r == nil || r.db == nil {
		return
	}
	row := LoginLog{
		Username:  clipText(username, 64),
		IP:        clipText(ip, 64),
		UserAgent: clipText(agent, 256),
		Success:   success,
		Message:   clipText(message, 200),
		CreatedAt: time.Now(),
	}
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		slog.Error("记录登录日志失败", "err", err.Error(), "user", row.Username, "ip", row.IP)
		return
	}
	if success {
		slog.Info("登录成功", "user", row.Username, "ip", row.IP)
		return
	}
	slog.Info("登录失败", "user", row.Username, "ip", row.IP, "reason", row.Message)
}

// SearchLoginLogs 分页查询登录日志。
func (r *Resource) SearchLoginLogs(ctx context.Context, search *LoginLogSearch) (response.PageResponse[LoginLogSimple], error) {
	if search == nil {
		return response.PageResponse[LoginLogSimple]{}, errors.BadRequest("请求格式不正确")
	}
	if search.Page < 1 {
		search.Page = 1
	}
	if search.PageSize < 1 {
		search.PageSize = 20
	}
	if search.PageSize > 200 {
		return response.PageResponse[LoginLogSimple]{}, errors.BadRequest("每页数量不能超过 200")
	}
	q := r.db.WithContext(ctx).Model(&LoginLog{})
	if name := strings.TrimSpace(search.Username); name != "" {
		q = q.Where("username = ?", name)
	}
	if kw := strings.TrimSpace(search.Keyword); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("username LIKE ? OR ip LIKE ? OR message LIKE ?", like, like, like)
	}
	switch search.Result {
	case "success":
		q = q.Where("success = ?", true)
	case "fail":
		q = q.Where("success = ?", false)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return response.PageResponse[LoginLogSimple]{}, errors.Internal("查询登录日志失败")
	}
	items := make([]LoginLog, 0)
	if err := q.Order("created_at desc, id desc").Offset((search.Page - 1) * search.PageSize).Limit(search.PageSize).Find(&items).Error; err != nil {
		return response.PageResponse[LoginLogSimple]{}, errors.Internal("查询登录日志失败")
	}
	return response.Page(items, total, search.Page, search.PageSize), nil
}

func clipText(s string, max int) string {
	s = strings.TrimSpace(s)
	if s == "" || max <= 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	out := b.String()
	if len(out) <= max {
		return out
	}
	runes := []rune(out)
	for len(runes) > 0 && len(string(runes)) > max {
		runes = runes[:len(runes)-1]
	}
	out = string(runes)
	if !utf8.ValidString(out) {
		return ""
	}
	return out
}
