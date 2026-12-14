package desktop

import "time"

// Host 是一台保存的 Windows 远程桌面。密码只以密文保存，接口不返回。
type Host struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	Name        string    `gorm:"size:80;not null" json:"name"`
	Address     string    `gorm:"size:255;not null" json:"-"`
	Port        int       `gorm:"not null" json:"port"`
	Username    string    `gorm:"size:64;not null" json:"username"`
	Domain      string    `gorm:"size:64" json:"domain"`
	PasswordEnc string    `gorm:"type:text" json:"-"`
	CreatedBy   string    `gorm:"size:64" json:"-"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func (Host) TableName() string { return "desktop_hosts" }
