# NWatch 软件介绍

NWatch 是一个面向 Linux 环境的轻量级服务可用性监控平台。它回答的问题很具体：服务现在能不能访问，证书还有多久过期，主机资源用了多少，出了问题有没有立刻通知到人。除此之外，它还集成了日常运维最常用的工具——在线终端、SSH 远程终端、Windows 远程桌面、文件管理、离线下载、Docker 与 Kubernetes 管理——让一台装了 NWatch 的机器同时成为一个小型运维工作台。

整个系统默认只需要一个二进制、一个 SQLite 文件和一份配置：

```text
nwatch
configs/
data/app.db
```

不依赖 MySQL、Redis 或消息队列。前端构建产物直接嵌入二进制，部署时复制一个文件即可运行。需要时也可以把数据放到 MySQL 或 PostgreSQL（见[数据库支持](#数据库支持)）。

## 功能总览

- **服务监控**：HTTP/HTTPS 检查（方法、请求头、状态码、响应内容、超时）、TCP 端口连通性、HTTPS 证书到期监控
- **主机资源**：本机 CPU、内存、磁盘 15 秒采样，1 小时到 7 天趋势；进程列表可按 CPU 或内存排序，支持进程级监控告警
- **自动化**：定时任务（cron 表达式执行脚本或发起 HTTP 请求）、脚本执行（页面手动触发，记录退出码和输出）
- **运维工具**：在线终端（本机 Shell）、SSH 远程终端、Windows 远程桌面（RDP，含剪贴板和文件传输）、电脑文件（资源管理器式浏览/上传/下载/预览）、离线下载（HTTP/FTP/种子）
- **容器管理**：systemd 服务、Docker 容器与镜像、Kubernetes 工作负载
- **告警通知**：钉钉（支持加签）、企业微信、Webhook、邮件；异常后 15 秒、45 秒、每分钟持续通知直到恢复；证书按 30/14/7/3/1/0 天阈值各提醒一次
- **管理**：基于角色的访问控制（管理员/运维/只读，可自定义）、登录日志、运行日志、配置导入导出、SQLite 在线备份、监控 Excel 导入导出

## 技术栈与架构

- **后端**：Go + Gin + GORM，依赖注入使用 Fx，静态检查与集成测试覆盖核心链路
- **前端**：Vue 3 + Vite，构建产物嵌入 Go 二进制，单文件交付
- **存储**：默认 SQLite（WAL），可选 MySQL / PostgreSQL / SQL Server
- **协议**：HTTP/HTTPS（REST + WebSocket）、SSH（远程终端/文件）、RDP（远程桌面）、FTP/FTPS（离线下载）、BitTorrent（种子下载）
- **安全**：bcrypt 密码哈希、JWT 登录令牌、AES-GCM 加密保存主机密码与私钥、RBAC 权限控制（菜单与接口双重校验）

代码按 platform / modules / app 三层组织：platform 承载配置、数据库、响应、中间件等横切能力；modules 按业务分组（monitoring、notify、jobs、ops、admin）；app 是组合根。详见 [架构说明](architecture.md)。

## 快速开始

```bash
make build                              # 前端 + Go 构建，产物为当前目录下的 nwatch
export APP_ADMIN_PASSWORD='your-password'
APP_PROFILE=dev ./nwatch
```

浏览器打开 `http://127.0.0.1:8080`。未设置密码时初始账号是 `admin` / `admin`，启动日志会提示尽快修改。

生产环境推荐使用 systemd 安装脚本：

```bash
sudo env APP_ADMIN_PASSWORD='your-password' ./scripts/install-linux.sh
```

脚本把二进制放到 `/opt/nwatch`、配置放到 `/opt/nwatch/configs`、数据放到 `/var/lib/nwatch`，创建专用用户与 systemd 单元并立即启动。详见 [部署说明](deployment.md)。

## 配置

统一放在 `configs/`：`application.yaml` 是基础配置，`application-dev.yaml` / `application-pro.yaml` 是 profile 差异配置。覆盖顺序：基础配置 < profile 配置 < 环境变量（`APP_*`）< 命令行。

启动定位参数：`--base-dir`、`--config-dir`、`--data-dir`、`--profile`（或对应 `APP_BASE_DIR` 等环境变量）。密码不要写进文件，用环境变量注入：`APP_ADMIN_PASSWORD`、`APP_JWT_SECRET`、`APP_DATABASE_DSN` 等。完整字段字典见 [部署说明](deployment.md)。

## 页面功能导览

以下截图均在演示模式下截取，数据为内置样例，不包含真实主机与凭据。

### 系统总览

登录后的首页。顶部是三张资源卡片（CPU、内存、磁盘），下方是监控统计（总数、正常、异常、暂停）、24 小时响应时间趋势和 24 小时可用率环形图。服务异常时顶部会出现红色横幅，列出需要注意的监控。

![系统总览](images/dashboard.png)

### 主机资源

展示本机 CPU、内存、磁盘的实时使用率与 1 小时到 7 天的历史趋势（15 秒采样，保留 7 天）。下方进程列表可按 CPU 或内存排序，点击「监控」可把某个进程加入监控：进程停止时按通知渠道告警，也可以设置 CPU、内存阈值。进程重启后按名称或命令行继续识别，不依赖 PID。

![主机资源](images/resources.png)

### 监控列表

所有监控项的列表，支持按名称、类型、状态、分组筛选，列表/卡片两种视图。每行显示当前状态、响应时间、24 小时可用率和最近检测时间。连续失败才标记为异常，恢复也可要求连续成功，避免抖动误报。

工具栏支持：导出/导入 Excel（批量修改和迁移）、导出/导入网络请求（四列简表）、下载导入模板。导出的 Excel 包含「说明」页，逐列解释填写规则。

![监控列表](images/monitors.png)

### 系统服务

调用本机 `systemctl` 列出 service 单元，可以启动、停止、重启，日志通过 `journalctl -u` 读取（默认 200 行，最多 500 行）。服务名只接受合法的 systemd 单元名，命令不经过 shell。没有 `systemctl` 的环境页面会提示不可用，可用 `APP_SERVICE_ENABLED=false` 整体关闭。

![系统服务](images/services.png)

### Docker

调用本机 `docker` 客户端列出容器和镜像，容器可以启动、停止、重启，日志通过 `docker logs` 读取。容器名只接受字母、数字、下划线、点和横线。这里不进入容器，也不删除容器或镜像。可用 `APP_DOCKER_ENABLED=false` 关闭。

![Docker](images/docker.png)

### 脚本执行

在页面上编写脚本并立即执行，命令通过 `sh -c` 运行，执行身份与 NWatch 进程相同。超时后会终止脚本及其子进程，输出限 16KB。执行记录保留 5 天（可改为移入存档表），记录退出码、耗时和输出内容。

![脚本执行](images/scripts.png)

### 定时任务

用 5 段 cron 表达式调度，也支持 `@hourly`、`@daily` 等宏。任务可以是脚本，也可以是 HTTP/HTTPS 请求（GET，以及 POST 的 JSON、Form、FormData、XML、Text）。执行时间按系统配置里的时区计算；任务还在跑时下一次到点会被跳过，同一任务不会并行执行。

![定时任务](images/cron.png)

### 电脑文件

按资源管理器的方式浏览本机文件夹：左侧快速访问和磁盘，上方地址栏，双击进入文件夹。支持上传文件和整个文件夹（保留目录结构，8MB 分段上传，断点续传），下载文件夹或多项时自动打成 zip。图片、PDF、文本、Markdown、CSV、Word、Excel、PowerPoint 可以直接在页面里预览。

默认能访问进程权限范围内的全部目录；在 `files.roots` 配置绝对路径后，页面不能走到这些目录之外，符号链接也不行。单个文件最大 2GB（`files.max_upload_mb` 可调）。可用 `APP_FILES_ENABLED=false` 关闭。

![电脑文件](images/files.png)

### 离线下载

把文件下载到本机，关掉页面也会继续。支持 HTTP/HTTPS（断点续传）、FTP/FTPS、磁力链接和 `.torrent` 种子（下载完成后停止做种）。一次最多同时下载 3 个（可调至 8 个），单个任务默认不超过 20GB。保存目录默认是数据目录下的 `downloads`。接口返回的地址会去掉 FTP 密码。

![离线下载](images/downloads.png)

### 在线终端

通过 WebSocket 连接本机 Shell，Linux 上使用 bash 或 sh，Windows 10 1809 及以上通过 ConPTY 使用 PowerShell 或 cmd。页面先申请 30 秒内有效的一次性连接凭证再升级连接，长期令牌不出现在地址栏。可同时打开多个终端标签页，空闲 15 分钟断开，单次最长 4 小时。

会话的建立和断开写进运行日志；用户提交的命令同时写入运行日志和命令记录（包含登录用户、会话编号、来源地址），命令记录保留 30 天。屏幕上是密码提示时，随后输入的内容不会记录。

![在线终端](images/shell.png)

### 远程终端

用账号密码或登录证书连接其他 SSH 主机。证书管理支持上传/粘贴已有私钥（含带口令的 OpenSSH/PEM），也可以生成 Ed25519 或 RSA；列表只显示公钥和指纹，私钥加密保存。第一次连接会显示主机密钥指纹，确认后才登录并记住；指纹变化必须再次确认。

连接后可以在「终端」「文件夹」「监控」三个标签页之间切换：文件夹与电脑文件功能相同；监控每 4 秒读取远程主机的 CPU、内存、负载、磁盘和进程，只在页面显示，不写入历史。密码和私钥不会出现在接口返回里。

![远程终端](images/remote.png)

### 远程桌面

用账号密码连接 Windows 远程桌面（RDP，默认端口 3389）。域可以留空（本机账号），也可以写成 `CORP`，连接时按 `CORP\用户名` 登录。密码用 AES-GCM 加密保存，列表和连接结果里都不会出现。主机列表可以导出（含密码，方便迁移）和导入（按名称新建或更新）。

连接后画面显示在页面里，支持键盘、鼠标和滚轮操作，页面上提供 Ctrl+Alt+Del 按钮。分辨率可选 1280×720、1366×768、1600×900、1920×1080。按键按物理键位发送；输入中文需要先在 Windows 里打开输入法。空闲 15 分钟断开，单次最长 4 小时，同时最多 8 个会话。

本机和远程电脑之间可以互相复制粘贴文字。传文件也走剪贴板：点「上传文件」「上传文件夹」，或者把文件拖到画面上，传完后在远程电脑里按 Ctrl+V 粘贴到要放的位置；在远程电脑里复制文件或文件夹后，页面上方出现下载入口，多个文件打成 zip。单个文件上限与电脑文件相同（默认 2GB）。文字剪贴板和文件传输可以用 `desktop.clipboard`、`desktop.file_transfer` 分别关掉。

![远程桌面](images/desktop.png)

### HTTPS 证书

汇总所有 HTTPS 监控的证书信息，按剩余天数升序排列，快过期的排在最前面。展示到期时间、剩余天数、颁发机构和状态。证书按 30/14/7/3/1/0 天阈值各提醒一次。

![HTTPS 证书](images/certificates.png)

### 告警事件

只在状态变化时记录，同一次故障不会重复通知。每条事件包含时间、监控、事件类型、状态变化（如 UP → DOWN）和失败说明。

![告警事件](images/events.png)

### 通知渠道

支持钉钉（可加签）、企业微信、自定义 Webhook 和邮件。每个渠道可以单独测试、启停。服务异常后 15 秒通知一次、45 秒再通知一次，之后每 1 分钟通知一次直到恢复；关闭的渠道不发送。某一封邮件发送失败会持续重试直到成功。通知结果写入通知日志。

![通知渠道](images/notifiers.png)

### 登录日志

记录每一次登录成功和失败：时间、账号、来源 IP、User-Agent 和结果，不记录密码。保留 180 天，可按账号、结果和时间筛选。

![登录日志](images/login-logs.png)

### 用户与角色

基于角色的访问控制。内置三个角色：管理员（全部权限）、运维（管理监控、通知、脚本、容器、文件、远程终端等，不能改配置或管理账号）、只读（仅查看）。内置角色不能删除，管理员角色始终拥有全部权限；运维和只读的权限可以调整，也可以新建自定义角色。一个用户可以有多个角色，权限取并集。

没有对应权限时，菜单里不显示入口，直接调用接口返回 `{"code":403,...}`。

![用户与角色](images/access.png)

### 系统配置

集中管理运行参数：时区、默认检测间隔与超时、各类数据保留天数（检测日志 7 天、事件 365 天、分钟统计 90 天、小时统计 730 天、执行记录 5 天）、邮件通知（SMTP）、修改密码。备份与迁移支持手动下载 SQLite 在线备份（保留 7 天）、导出/导入全部配置。

![系统配置](images/settings.png)

## 安全设计

- 密码使用 bcrypt 哈希存储，接口和日志中不出现明文
- 登录令牌为 JWT，有效期可配置；修改密码后已发出的令牌在过期前仍有效
- 远程主机密码、SSH 私钥使用 AES-GCM 加密保存，密钥来自 `APP_JWT_SECRET`；更换密钥后已保存的凭据无法解密
- 菜单和接口双重权限校验，接口未授权返回 `{"code":403,...}`
- 在线终端记录每条命令的用户、会话和来源 IP；密码提示后的输入不记录
- 登录日志独立记录成功与失败，保留 180 天
- 健康端点 `GET /health/live`、`GET /health/ready` 无需认证，供负载均衡探活

## 数据库支持

默认 SQLite（`data/app.db`，WAL）。`database.driver` 还支持 `mysql`、`postgres`（或 `pgsql`）和 `sqlserver`，连接串用 `APP_DATABASE_DSN` 注入。数据库和账号需事先建好，表在启动时自动创建。MySQL 连接串需要 `parseTime=True`。SQLite、MySQL 8.0、PostgreSQL 16 跑过同一套集成测试；SQL Server 只实现了连接，未验证。

使用 MySQL/PostgreSQL 时，管理台的数据库备份和每日自动备份不适用，请改用 `mysqldump`、`pg_dump`。

## 接口约定

除登录和健康端点外，接口需要 `Authorization: Bearer <token>`。业务 API 成功与应用错误均返回 HTTP 200：单条成功是 `{"code":200,"msg":"success","data":...}`，分页原样输出 `{"data":[...],"total","page","page_size"}`，错误是 `{"code":400,"msg":"..."}`。完整端点清单见 [接口文档](api.md)。

## 相关文档

- [架构说明](architecture.md)：模块划分、分层与调用链
- [接口文档](api.md)：全部 REST 端点
- [数据库说明](database.md)：表结构与索引
- [部署说明](deployment.md)：配置字典、打包、systemd、Docker、备份
- [决策记录](decisions.md)：关键技术决策与权衡
