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

// HostView 是会话列表和详情。
type HostView struct {
	ID          uint      `json:"id"`
	Name        string    `json:"name"`
	Host        string    `json:"host"`
	Port        int       `json:"port"`
	Username    string    `json:"username"`
	AuthMode    string    `json:"authMode"`
	HasPassword bool      `json:"hasPassword"`
	KeyID       uint      `json:"keyId"`
	KeyName     string    `json:"keyName"`
	HostKey     string    `json:"hostKey"`
	HostKeyType string    `json:"hostKeyType"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// KeyView 是证书列表。不含私钥。
type KeyView struct {
	ID          uint      `json:"id"`
	Name        string    `json:"name"`
	Type        string    `json:"type"`
	Fingerprint string    `json:"fingerprint"`
	PublicKey   string    `json:"publicKey"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// ConnectResult 是一次连接的结果。status 为 confirm 时还没有打开会话。
type ConnectResult struct {
	Status      string `json:"status"`
	Changed     bool   `json:"changed,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	KeyType     string `json:"keyType,omitempty"`
	SessionID   string `json:"sessionId,omitempty"`
	Ticket      string `json:"ticket,omitempty"`
	HostID      uint   `json:"hostId,omitempty"`
	Name        string `json:"name,omitempty"`
	Host        string `json:"host,omitempty"`
	Port        int    `json:"port,omitempty"`
	Username    string `json:"username,omitempty"`
}

func (h Host) View(keyName string) HostView {
	return HostView{
		ID:          h.ID,
		Name:        h.Name,
		Host:        h.Address,
		Port:        h.Port,
		Username:    h.Username,
		AuthMode:    h.AuthMode,
		HasPassword: h.PasswordEnc != "",
		KeyID:       h.KeyID,
		KeyName:     keyName,
		HostKey:     h.HostKey,
		HostKeyType: h.HostKeyType,
		UpdatedAt:   h.UpdatedAt,
	}
}

func (k Key) View() KeyView {
	return KeyView{
		ID:          k.ID,
		Name:        k.Name,
		Type:        k.Type,
		Fingerprint: k.Fingerprint,
		PublicKey:   k.Public,
		UpdatedAt:   k.UpdatedAt,
	}
}
