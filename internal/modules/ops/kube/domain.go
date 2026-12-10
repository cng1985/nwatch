package kube

// KubeNamespaceSearch 是命名空间查询参数。
type KubeNamespaceSearch struct{}

// KubeNamespaceListResponse 是命名空间列表结果。
type KubeNamespaceListResponse = NamespaceList

// KubeResourceSearch 是资源列表查询参数。
type KubeResourceSearch struct {
	Kind      string `form:"kind"`
	Namespace string `form:"namespace"`
	Query     string `form:"q"`
}

// KubeResourceListResponse 是资源列表结果。
type KubeResourceListResponse = ListResult

// KubeWorkloadRequest 是工作负载操作参数。
type KubeWorkloadRequest struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// KubeWorkloadResponse 是工作负载操作结果。
type KubeWorkloadResponse struct {
	OK        bool   `json:"ok"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Action    string `json:"action"`
}

// KubeScaleRequest 是副本数调整参数。
type KubeScaleRequest struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Replicas  *int   `json:"replicas"`
}

// KubeScaleResponse 是副本数调整结果。
type KubeScaleResponse struct {
	OK        bool   `json:"ok"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Replicas  int    `json:"replicas"`
}

// KubePodRequest 是 Pod 操作参数。
type KubePodRequest struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// KubePodResponse 是 Pod 操作结果。
type KubePodResponse struct {
	OK        bool   `json:"ok"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Action    string `json:"action"`
}

// KubePodLogsRequest 是 Pod 日志查询参数。
type KubePodLogsRequest struct {
	Namespace string `form:"namespace"`
	Name      string `form:"name"`
	Container string `form:"container"`
	Lines     int    `form:"lines"`
}

// KubePodLogsResponse 是 Pod 日志结果。
type KubePodLogsResponse = Logs
