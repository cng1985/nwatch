package docker

// DockerContainerSearch 是容器列表查询参数。
type DockerContainerSearch struct {
	State string `form:"state"`
	Query string `form:"q"`
}

// DockerContainerListResponse 是容器列表结果。
type DockerContainerListResponse = ContainerList

// DockerImageSearch 是镜像列表查询参数。
type DockerImageSearch struct {
	Query string `form:"q"`
}

// DockerImageListResponse 是镜像列表结果。
type DockerImageListResponse = ImageList

// DockerActionRequest 是容器操作参数。
type DockerActionRequest struct {
	Name   string `json:"name"`
	Action string `json:"action"`
}

// DockerActionResponse 是容器操作结果。
type DockerActionResponse struct {
	OK     bool   `json:"ok"`
	Name   string `json:"name"`
	Action string `json:"action"`
}

// DockerLogsRequest 是容器日志查询参数。
type DockerLogsRequest struct {
	Name  string `form:"name"`
	Lines int    `form:"lines"`
}

// DockerLogsResponse 是容器日志结果。
type DockerLogsResponse = Logs
