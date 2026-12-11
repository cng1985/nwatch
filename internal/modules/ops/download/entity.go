package download

import "time"

const (
	StatusQueued      = "queued"
	StatusDownloading = "downloading"
	StatusPaused      = "paused"
	StatusCompleted   = "completed"
	StatusFailed      = "failed"

	SchemeHTTP   = "http"
	SchemeHTTPS  = "https"
	SchemeFTP    = "ftp"
	SchemeFTPS   = "ftps"
	SchemeMagnet = "magnet"
	SchemeFile   = "torrent"
)

// Task 是一条离线下载任务。Source 可能含 FTP 密码，接口输出前会抹掉。
type Task struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	Name       string     `gorm:"size:180;not null" json:"name"`
	CustomName bool       `gorm:"not null" json:"-"`
	Source     string     `gorm:"type:text;not null" json:"-"`
	Scheme     string     `gorm:"size:16;index" json:"scheme"`
	Status     string     `gorm:"size:16;index" json:"status"`
	Size       int64      `json:"size"`
	Done       int64      `json:"done"`
	SavePath   string     `gorm:"size:1024" json:"savePath"`
	MetaPath   string     `gorm:"size:1024" json:"-"`
	Error      string     `gorm:"size:512" json:"error"`
	CreatedBy  string     `gorm:"size:64" json:"createdBy"`
	FinishedAt *time.Time `json:"finishedAt"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`

	Speed   int64   `gorm:"-" json:"speed"`
	Percent float64 `gorm:"-" json:"percent"`
	Display string  `gorm:"-" json:"source"`
}

func (Task) TableName() string { return "download_tasks" }

func (t *Task) fillView() {
	if t.Size > 0 {
		t.Percent = float64(t.Done) / float64(t.Size) * 100
		if t.Percent > 100 {
			t.Percent = 100
		}
	}
	t.Display = redactSource(t.Source, t.Scheme)
}
