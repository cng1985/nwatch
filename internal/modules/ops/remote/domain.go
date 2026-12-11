package remote

import "time"

// Info 是远程终端页面需要的开关。
type Info struct {
	Enabled        bool `json:"enabled"`
	MaxSessions    int  `json:"maxSessions"`
	IdleTimeoutSec int  `json:"idleTimeoutSec"`
	MaxLifetimeSec int  `json:"maxLifetimeSec"`
}

// HostRequest 是新建或修改会话的参数。
type HostRequest struct {
	Name     string `json:"name"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	AuthMode string `json:"authMode"`
	Password string `json:"password"`
	KeyID    uint   `json:"keyId"`
}

// KeyRequest 是新建、改名或生成证书的参数。
type KeyRequest struct {
	Name       string `json:"name"`
	PrivateKey string `json:"privateKey"`
	Passphrase string `json:"passphrase"`
	Type       string `json:"type"`
}

// ConnectRequest 是打开远程会话的参数。
type ConnectRequest struct {
	HostID        uint   `json:"hostId"`
	Password      string `json:"password"`
	AcceptHostKey bool   `json:"acceptHostKey"`
}

// HostResponse 是会话列表和详情。
type HostResponse struct {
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

// KeyResponse 是证书列表。不含私钥。
type KeyResponse struct {
	ID          uint      `json:"id"`
	Name        string    `json:"name"`
	Type        string    `json:"type"`
	Fingerprint string    `json:"fingerprint"`
	PublicKey   string    `json:"publicKey"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// ConnectResponse 是一次连接的结果。status 为 confirm 时还没有打开会话。
type ConnectResponse struct {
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

// HostFile 是主机列表的导入导出文件。
type HostFile struct {
	Version int            `json:"version"`
	Hosts   []HostExchange `json:"hosts"`
}

// HostExchange 是一台主机。密码只出现在导出文件里，列表接口不返回。
type HostExchange struct {
	Name        string `json:"name"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	AuthMode    string `json:"authMode"`
	Password    string `json:"password,omitempty"`
	KeyName     string `json:"keyName,omitempty"`
	HostKey     string `json:"hostKey,omitempty"`
	HostKeyType string `json:"hostKeyType,omitempty"`
}

// HostImportResponse 是一次导入新建和更新的数量。
type HostImportResponse struct {
	Created int      `json:"created"`
	Updated int      `json:"updated"`
	Notes   []string `json:"notes,omitempty"`
}
