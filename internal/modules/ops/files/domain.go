package files

import "time"

// ListSearch 是目录列表查询参数。
type ListSearch struct {
	Path   string `form:"path"`
	Hidden string `form:"hidden"`
}

// MkdirRequest 是新建文件夹参数。
type MkdirRequest struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// RenameRequest 是重命名参数。
type RenameRequest struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// DeleteRequest 是删除参数。
type DeleteRequest struct {
	Paths []string `json:"paths"`
}

// DownloadRequest 是下载参数。
type DownloadRequest struct {
	Path  string   `json:"path"`
	Paths []string `json:"paths"`
}

// PreviewSearch 是预览查询参数。
type PreviewSearch struct {
	Path string `form:"path"`
}

// Crumb 是地址栏上的一层。
type Crumb struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// Entry 是列表中的一项。
type Entry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	Dir     bool      `json:"dir"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
	Ext     string    `json:"ext"`
	Hidden  bool      `json:"hidden"`
	Symlink bool      `json:"symlink"`
	Kind    string    `json:"kind"`
}

// Place 是左侧的快捷位置或磁盘。
type Place struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	Kind string `json:"kind"`
}

// PlacesResult 是文件夹首页需要的位置。
type PlacesResult struct {
	Enabled   bool    `json:"enabled"`
	Separator string  `json:"separator"`
	Home      string  `json:"home"`
	MaxUpload int64   `json:"maxUpload"`
	Places    []Place `json:"places"`
	Drives    []Place `json:"drives"`
	Reason    string  `json:"reason,omitempty"`
}

// ListResult 是一个目录的内容。
type ListResult struct {
	Enabled   bool    `json:"enabled"`
	Path      string  `json:"path"`
	Parent    string  `json:"parent"`
	Name      string  `json:"name"`
	Computer  bool    `json:"computer"`
	Truncated bool    `json:"truncated"`
	Crumbs    []Crumb `json:"crumbs"`
	Items     []Entry `json:"items"`
}

// DeleteFailure 是批量删除里失败的一项。
type DeleteFailure struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

// DeleteResult 是批量删除的结果。
type DeleteResult struct {
	Deleted int             `json:"deleted"`
	Failed  []DeleteFailure `json:"failed"`
}
