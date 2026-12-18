package desktop

import "time"

// Info 是远程桌面页面需要的开关。
type Info struct {
	Enabled        bool `json:"enabled"`
	MaxSessions    int  `json:"maxSessions"`
	IdleTimeoutSec int  `json:"idleTimeoutSec"`
	MaxLifetimeSec int  `json:"maxLifetimeSec"`
	Clipboard      bool `json:"clipboard"`
	FileTransfer   bool `json:"fileTransfer"`
	MaxUploadMB    int  `json:"maxUploadMB"`
}

// UploadBegin 是一批上传的编号。
type UploadBegin struct {
	Batch string `json:"batch"`
}

// UploadPart 是写完一段之后这个文件的大小。
type UploadPart struct {
	Size int64 `json:"size"`
}

// DownloadTicket 是一次下载的地址票据。
type DownloadTicket struct {
	Ticket string `json:"ticket"`
}

// HostRequest 是新建或修改主机的参数。
type HostRequest struct {
	Name     string `json:"name"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Domain   string `json:"domain"`
	Password string `json:"password"`
}

// ConnectRequest 是打开远程桌面的参数。
type ConnectRequest struct {
	HostID   uint   `json:"hostId"`
	Password string `json:"password"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

// HostResponse 是主机列表和详情。不含密码。
type HostResponse struct {
	ID          uint      `json:"id"`
	Name        string    `json:"name"`
	Host        string    `json:"host"`
	Port        int       `json:"port"`
	Username    string    `json:"username"`
	Domain      string    `json:"domain"`
	HasPassword bool      `json:"hasPassword"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// ConnectResponse 是一次已经打开的桌面会话。
type ConnectResponse struct {
	SessionID string `json:"sessionId"`
	Ticket    string `json:"ticket"`
	HostID    uint   `json:"hostId"`
	Name      string `json:"name"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Username  string `json:"username"`
	Domain    string `json:"domain"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}

// HostFile 是主机列表的导入导出文件。
type HostFile struct {
	Version int            `json:"version"`
	Hosts   []HostExchange `json:"hosts"`
}

// HostExchange 是一台主机。密码只出现在导出文件里。
type HostExchange struct {
	Name     string `json:"name"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Domain   string `json:"domain,omitempty"`
	Password string `json:"password,omitempty"`
}

// HostImportResponse 是一次导入新建和更新的数量。
type HostImportResponse struct {
	Created int      `json:"created"`
	Updated int      `json:"updated"`
	Notes   []string `json:"notes,omitempty"`
}
