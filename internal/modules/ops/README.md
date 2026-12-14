# ops 分组

运维操作分组。均为非数据库适配模块：Controller → Resource → Manager（外部命令适配）。

| 子模块 | 职责 | 数据所有权 |
| --- | --- | --- |
| shell | 在线终端会话、一次性连接票据、命令审计查询 | shell_commands（审计） |
| service | systemd 服务列表/启停/日志（systemctl、journalctl） | 无持久化 |
| docker | 容器/镜像列表、启停、日志（docker 客户端） | 无持久化 |
| kube | Kubernetes 资源查看、重启、伸缩、删 Pod、日志（kubectl） | 无持久化 |
| files | 本机文件夹浏览、上传、下载和预览。文件系统能力在 Manager，业务编排在 Resource | 无数据库；上传临时文件在数据目录 |
| download | 离线下载：HTTP、FTP 和种子 | download_tasks |
| remote | 远程终端。三个业务能力：保存的主机、登录证书、已打开的 SSH 会话（终端、远程文件夹和资源查看共用同一条连接） | remote_hosts、remote_keys |
| desktop | Windows 远程桌面。两个业务能力：保存的主机、已打开的 RDP 会话 | desktop_hosts |

remote 的持久化在 `repository.go`，请求和响应在 `domain.go`，实体到响应的转换在 `convert.go`。主机导入在 Repository 事务里一次性提交。files 不另设 Service 层，本机文件访问由 Manager 完成。

## 允许依赖

- platform/*。无跨分组依赖；被 monitoring/maintenance 引用清理命令审计。

## 安全边界

- 外部命令不经过 shell，名称白名单校验；能力可通过配置关闭。
- 终端票据一次性且 30 秒有效，跨站来源拒绝；命令审计记录登录用户、会话与来源。
