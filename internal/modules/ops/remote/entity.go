package remote

import "time"

const (
	AuthPassword = "password"
	AuthKey      = "key"
)

// Host 是一条保存的远程会话。密码只以密文保存，接口不返回。
type Host struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	Name        string    `gorm:"size:80;not null" json:"name"`
	Address     string    `gorm:"size:255;not null" json:"-"`
	Port        int       `gorm:"not null" json:"port"`
	Username    string    `gorm:"size:64;not null" json:"username"`
	AuthMode    string    `gorm:"size:16;not null" json:"authMode"`
	PasswordEnc string    `gorm:"type:text" json:"-"`
	KeyID       uint      `gorm:"index" json:"keyId"`
	HostKey     string    `gorm:"size:128" json:"hostKey"`
	HostKeyType string    `gorm:"size:64" json:"hostKeyType"`
	CreatedBy   string    `gorm:"size:64" json:"-"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func (Host) TableName() string { return "remote_hosts" }

// Key 是一张登录证书。私钥只以密文保存，列表接口不返回。
type Key struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	Name        string    `gorm:"size:80;not null;uniqueIndex" json:"name"`
	Type        string    `gorm:"size:32" json:"type"`
	Fingerprint string    `gorm:"size:128" json:"fingerprint"`
	Public      string    `gorm:"type:text" json:"-"`
	PrivateEnc  string    `gorm:"type:text" json:"-"`
	CreatedBy   string    `gorm:"size:64" json:"-"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func (Key) TableName() string { return "remote_keys" }
