# NWatch

面向 Linux 环境的轻量级服务可用性监控。回答的问题很具体：服务现在能不能访问，证书还有多久过期，出了问题有没有立刻通知到人。

默认只需要一个二进制、一个 SQLite 文件和一份配置：

```text
nwatch
configs/
data/app.db
```

不依赖 MySQL、Redis 或消息队列。需要时也可以把数据放在 MySQL 或 PostgreSQL 里，见「数据库支持」。

带截图的完整介绍见 [docs/introduction.md](docs/introduction.md)。

## 能力

- HTTP/HTTPS 检查：方法、请求头、状态码、响应内容、超时和响应时间
- HTTPS 证书：到期时间、剩余天数、颁发机构、主机名和证书链
- TCP 端口连通性
- 本机 CPU、内存、磁盘：15 秒采样，1 小时到 7 天趋势；可按使用率阈值告警。进程可按 CPU 或内存排序查看
- 进程监控：从本机进程中选择程序。进程停止后按现有通知渠道提醒；也可设置 CPU、内存阈值，超过后同样告警。进程重启后按进程名或命令行继续识别，不依赖 PID
- 脚本执行：定时检查或在页面上手动执行，记录退出码和输出
- 执行记录保留：定时任务和脚本的执行记录默认保留 5 天，超期后删除，也可以改为移入存档表
- 定时任务：用 5 段 cron 表达式执行脚本，或发起 HTTP/HTTPS 请求。POST 支持 JSON、Form、FormData、XML 和 Text。时间按系统配置里的时区计算，同一个任务不会重叠执行
- 在线终端：登录后在管理台打开本机交互式 Shell。Linux 使用 bash 或 sh，Windows 10 1809 及以上通过 ConPTY 使用 PowerShell 或 cmd
- 电脑文件：按资源管理器的方式浏览本机文件夹，上传文件和文件夹，下载，并预览图片、PDF、文本、Word、Excel 和 PowerPoint
- 离线下载：把 HTTP、HTTPS、FTP、FTPS 和种子（磁力链接或 .torrent）下载到本机，关掉页面也会继续
- 远程终端：用账号密码或登录证书连接 SSH 主机，打开终端，并按电脑文件的方式访问远程文件夹
- 远程桌面：用账号密码连接 Windows 远程桌面，在管理台里看画面并用鼠标和键盘操作。可以互相复制粘贴文字，上传文件、文件夹，下载远程电脑里复制的文件
- 系统服务：在管理台列出本机 systemd 服务，启动、停止、重启，并用 journalctl 查看日志
- Docker：列出本机容器和镜像，启动、停止、重启容器，并查看日志
- Kubernetes：列出 Pod、Deployment、StatefulSet、DaemonSet 和 Service，滚动重启、调整副本，删除 Pod，并查看 Pod 日志
- 运行日志：在管理台查看进程日志，保留 7 天
- 调度器每秒领取到期任务，固定大小的工作池执行，同一个监控不会重叠检查
- 连续失败后才标记为异常，恢复也可要求连续成功
- 钉钉（支持加签）、企业微信、Webhook，通知异步发送并记录结果
- 邮件和所有已启用的通知渠道：连续失败达到阈值后，15 秒通知一次，45 秒再通知一次，之后每 1 分钟通知一次，直到服务恢复。关闭的渠道不发送。某一封邮件发送失败会持续重试，直到成功
- 证书按 30/14/7/3/1/0 天阈值各提醒一次
- 检测历史、分钟/小时/天统计、1 小时到 30 天可用率
- Web 管理台：总览、主机资源、系统服务、Docker、Kubernetes、监控、脚本执行、定时任务、在线终端、远程终端、远程桌面、电脑文件、离线下载、证书、告警、通知、运行日志、分组、用户与角色、系统配置
- 基于角色的访问控制：内置管理员、运维、只读，也可以自定义角色。一个用户可以有多个角色，菜单和接口都按权限控制
- 配置导入导出，SQLite 备份
- 监控列表导出、导入 Excel，便于批量修改和迁移

## 代码结构

按《Go 项目结构与开发标准规范》（v3.4）组织：platform 承载横切能力，modules 按业务分组，app 是组合根。业务调用链为 Controller → Resource → Repository/适配器，公开方法统一 `y=f(x)` 外壳（Response/PageResponse）。

```text
cmd/server/main.go        进程入口，仅调用 app.Run()
internal/app/             组合根：启动、模块组合、受控迁移与幂等初始化
internal/platform/
  config/                 configs/ 三文件加载、profile 覆盖、环境变量与校验
  database/               SQLite（默认）与 mysql/postgres/sqlserver 连接
  response/ errors/       统一响应外壳与错误分类、应用码
  middleware/ routing/    认证、授权、恢复、请求标识；路由注册契约
  server/                 Gin 引擎、健康端点与 HTTP 生命周期
  retention/              执行记录超期后的删除与存档
  logging/ auth/ settings/ domain/ httpreq/ version/
internal/modules/
  migrations/             受控迁移模型清单
  monitoring/             监控分组：monitor、group、checker、scheduler、state、
                          metric、alert、dashboard、host、maintenance、script、shared
  notify/                 通知分组：notifier（渠道）、mailer（邮件）
  jobs/                   任务分组：cronjob
  ops/                    运维分组：shell、service、docker、kube、files、download、remote、desktop
  admin/                  系统管理分组：access、settings、backup、logview
configs/                  application.yaml、application-dev.yaml、application-pro.yaml
web/                      Vue 3 管理台（src/）+ 构建产物（dist/）与 Go 嵌入
scripts/                  build-platforms.cmd、build-platforms.ps1、install-linux.sh
deploy/                   环境变量示例
tests/                    跨模块集成测试
docs/                     架构、接口、数据库、部署、验收与决策记录
```

## 构建

需要本机已安装 Go 和 Node.js。脚本先构建前端（写入 `web/dist` 并嵌入二进制），再分平台编译并打包到 `release/<系统>-<架构>/`：

```powershell
scripts\build-platforms.cmd                        # Windows：默认三个目标
scripts\build-platforms.cmd linux/amd64            # 指定目标
pwsh scripts/build-platforms.ps1 -SkipWeb          # 已有 web/dist 时跳过前端
```

也可以用 Makefile，产物是当前目录下的 `nwatch`：

```bash
make build
```

## 运行

```bash
make build
export APP_ADMIN_PASSWORD='your-password'
APP_PROFILE=dev ./nwatch
```

浏览器打开 `http://127.0.0.1:8080`。未设置密码时，初始账号是 `admin` / `admin`，启动日志会提示尽快修改。

只编译后端时，需要先构建前端：

```bash
cd web && npm install && npm run build
go build -o nwatch ./cmd/server
```

## 配置

统一放在 `configs/`：`application.yaml` 是基础配置，`application-dev.yaml` / `application-pro.yaml` 是 profile 差异配置，同一时间只加载基础 + 一个 profile。覆盖顺序：基础配置 < profile 配置 < 环境变量 < 命令行。

启动定位参数：`--base-dir`、`--config-dir`、`--data-dir`、`--profile`（或 `APP_BASE_DIR`、`APP_CONFIG_DIR`、`APP_DATA_DIR`、`APP_PROFILE`）。SQLite 相对路径相对 data-dir 解析。`--version` 输出版本后退出。

密码不要写进文件，使用环境变量（旧的 `NMONITOR_*` 名称作为已登记别名继续可用）：

```bash
APP_ADMIN_PASSWORD
APP_JWT_SECRET
APP_DATABASE_DSN
APP_SMTP_HOST / APP_SMTP_PORT / APP_SMTP_USERNAME / APP_SMTP_PASSWORD
APP_SMTP_FROM / APP_SMTP_TO / APP_SMTP_ENCRYPTION / APP_SMTP_ENABLED
APP_SHELL_ENABLED / APP_SERVICE_ENABLED / APP_DOCKER_ENABLED
APP_KUBERNETES_ENABLED / APP_KUBE_CONTEXT / APP_KUBECONFIG
APP_FILES_ENABLED / APP_FILES_MAX_UPLOAD_MB
APP_DOWNLOAD_ENABLED / APP_DOWNLOAD_DIR / APP_DOWNLOAD_TORRENT
APP_REMOTE_ENABLED
APP_DESKTOP_ENABLED / APP_DESKTOP_CLIPBOARD / APP_DESKTOP_FILE_TRANSFER
```

`APP_SMTP_ENCRYPTION` 可以是 `starttls`、`ssl` 或 `none`。收件人有多个时用逗号分隔。界面里保存的邮件配置会覆盖这里的环境变量。完整字段字典见 `docs/deployment.md`。

## systemd

在已经编译好的机器上，用脚本安装并启动服务（需要 root，且系统使用 systemd）：

```bash
sudo env APP_ADMIN_PASSWORD='your-password' ./scripts/install-linux.sh
```

脚本把二进制放到 `/opt/nwatch`、配置放到 `/opt/nwatch/configs`、数据放到 `/var/lib/nwatch`，创建专用用户 `nwatch` 与 systemd 单元（生产 profile=pro），设置开机启动并立即启动。已经存在的配置与环境文件不会被覆盖。再次执行会先停服务、更新二进制后重启；查看状态用 `systemctl status nwatch`，日志用 `journalctl -u nwatch`。

## Docker

```bash
docker build -t nwatch .
docker run --rm -p 8080:8080 \
  -e APP_PROFILE=pro -e APP_ADMIN_PASSWORD=your-password \
  -v nwatch-data:/var/lib/nwatch \
  nwatch
```

数据库路径在容器内是 `/var/lib/nwatch/app.db`。

## 接口

除 `POST /api/auth/login`、`GET /health/live`、`GET /health/ready`、`GET /health`、`GET /version` 外，接口需要 `Authorization: Bearer <token>`。

普通业务 JSON API 成功与应用错误均返回 HTTP 200：单条成功是 `{"code":200,"msg":"success","data":...}`，分页原样输出 `{"data":[...],"total","page","page_size"}`，错误是 `{"code":400,"msg":"..."}`。网络层错误仍可能是真实非 200。完整端点清单见 `docs/api.md`。

## 系统服务

管理台的「系统服务」调用本机 `systemctl` 列出 service 单元，并执行启动、停止和重启。日志通过 `journalctl -u` 读取，默认 200 行，最多 500 行。执行身份与进程相同。

服务名只接受 systemd 的 service 单元，不能包含空格、路径或 shell 元字符。`systemd.service` 和 `init.service` 不能在这里操作。命令不经过 shell。启动、停止、重启和失败原因会写进运行日志。

没有 `systemctl` 的环境仍可打开页面，接口会返回不可用原因。可以在配置的 `service` 段设置 `enabled: false`，或用 `APP_SERVICE_ENABLED=false` 关闭。用 root 安装的 systemd 服务可以直接操作；普通用户可能因权限不足只能查看，或在操作时看到 systemctl 返回的拒绝信息。

## Docker 管理

管理台的「Docker」调用本机 `docker` 客户端列出容器和镜像。容器可以启动、停止、重启，日志通过 `docker logs` 读取，默认 200 行，最多 500 行。执行身份与进程相同，命令不经过 shell。

容器名只接受字母、数字、下划线、点和横线，不能以横线开头，也不能包含空格或路径。这里不进入容器，也不删除容器或镜像。

没有 `docker` 或连不上守护进程时，页面会提示不可用。可以在配置的 `docker` 段设置 `enabled: false`，或用 `APP_DOCKER_ENABLED=false` 关闭。程序跑在容器里时，需要镜像内有 docker 客户端，并且能访问宿主机的 Docker 套接字，才会看到宿主机上的容器。

## Kubernetes

管理台的「Kubernetes」调用本机 `kubectl`。可以按命名空间查看 Pod、Deployment、StatefulSet、DaemonSet 和 Service。Deployment、StatefulSet 和 DaemonSet 可以滚动重启，前两类还可以把副本数改成 0 到 64。删除 Pod 后由控制器重建。Pod 日志通过 `kubectl logs` 读取，默认 200 行，最多 500 行。执行身份与进程相同，命令不经过 shell。

名称只接受 Kubernetes 的 DNS 名称。这里不提供进入容器的终端。

`kubernetes.context` 和 `kubernetes.kubeconfig` 留空时使用当前环境的默认 kubeconfig。也可以用 `APP_KUBE_CONTEXT` 和 `APP_KUBECONFIG` 覆盖。没有 `kubectl`，或 kubeconfig 不能访问集群时，页面会提示原因。可以设置 `kubernetes.enabled: false`，或用 `APP_KUBERNETES_ENABLED=false` 关闭。

## 进程

管理台的「主机资源」列出本机进程，可以按 CPU 或内存从高到低排序。CPU 按单个核心计算，多线程进程可以超过 100%。内存按常驻内存计算，并显示占物理内存的比例。列表约 15 秒刷新一次，默认显示占用最高的 80 个，最多 300 个。

`GET /api/host/processes` 接受 `sort=cpu` 或 `sort=memory`，以及 `limit`。

## 电脑文件

管理台的「电脑文件」用来浏览本机文件夹，交互和 Windows 资源管理器相近：左侧是快速访问和磁盘，上方是地址栏，中间按名称、修改日期、类型和大小列出内容。双击文件夹进入，双击文件时如果能预览就打开预览。

可以上传文件，也可以一次上传整个文件夹，目录结构会保留。同名普通文件会被覆盖。下载单个文件会直接保存；下载文件夹或同时选中多项时会打成 zip。图片和 PDF 在页面里打开，文本、Markdown、CSV、Word（docx）、Excel（xlsx）和 PowerPoint（pptx）也可以预览。旧版的 doc、xls、ppt 需要下载后用本地程序打开。

操作身份与进程相同。默认能访问进程权限范围内的全部目录。如果只想开放一部分，在 `files.roots` 里写目录的绝对路径，页面就不能走到这些目录外面，符号链接也不行。不能删除磁盘根目录，也不能删除 `files.roots` 里配置的目录本身。

单个文件最大 2GB，可以改 `files.max_upload_mb`，或用 `APP_FILES_MAX_UPLOAD_MB`，不能超过 2048。大文件按 8MB 一段上传，进度按字节显示。中断后再次上传同一个文件，会从已经写好的位置继续。关闭本功能可设置 `files.enabled: false`，或用 `APP_FILES_ENABLED=false`。

查看用 `files.read`，上传、新建、重命名和删除用 `files.write`。管理员拥有这两项。仍保持内置默认权限的运维和只读角色，启动时会补上电脑文件；已经改过权限的角色保持原样，需要在「用户与角色」里勾选。

## 离线下载

管理台的「离线下载」把文件下载到本机，关掉页面也会继续。点「新增下载」打开对话框，可以一次粘贴多条链接，或在同一个对话框里选择种子。任务列表可以按名称、链接和状态搜索。支持：

- HTTP、HTTPS，包括断点续传
- FTP，以及带 TLS 的 FTPS
- 磁力链接和 `.torrent` 种子。下载完成后停止，不再继续做种

同时最多下载 3 个，可以改 `download.max_concurrent`，最多 8 个。单个任务默认不超过 20GB，用 `download.max_file_mb` 调整。保存目录默认是数据目录下的 `downloads`，也可以设置 `download.dir`。

接口返回的地址会去掉 FTP 密码。关闭本功能可设置 `download.enabled: false`，或用 `APP_DOWNLOAD_ENABLED=false`。只关种子用 `download.torrent: false` 或 `APP_DOWNLOAD_TORRENT=false`。

查看用 `download.read`，添加、暂停、继续和删除用 `download.write`。仍保持内置默认权限的运维和只读角色，启动时会补上离线下载。

## 远程终端

管理台的「远程终端」用来连接其他 SSH 主机。左侧保存会话，可以按名称、主机和用户名搜索。登录方式可以是账号密码，也可以是事先维护好的登录证书。

证书管理可以上传或粘贴已有私钥（支持带口令的 OpenSSH 或 PEM），也可以生成 Ed25519 或 RSA。列表只显示公钥和指纹。私钥加密保存，需要时再导出。把公钥放到目标主机的 `authorized_keys` 后，选择这张证书即可登录。

第一次连接会显示主机密钥指纹，确认后才登录，并记住这台主机。如果以后指纹变了，必须再次确认。密码和私钥不会出现在接口返回里。

左侧会话列表可以收起，把空间留给终端。终端、文件夹和监控都可以全屏。终端里的「当前目录」会打开这台主机上 Shell 正在使用的文件夹。

连上之后可以在「终端」「文件夹」和「监控」之间切换。文件夹与「电脑文件」相同：浏览、上传文件和文件夹、下载、预览图片、PDF、文本和 Office 文档。远程上传大小与电脑文件共用 `files.max_upload_mb`，同样支持断点续传。监控每 4 秒读取一次远程主机的 CPU、内存、负载、磁盘和占用较高的进程，只在页面上显示，不写入监控历史。

默认空闲 15 分钟断开，单次最长 4 小时，同时最多 8 个会话。可以在配置的 `remote` 段调整，或用 `APP_REMOTE_ENABLED=false` 关闭。更换 JWT 密钥后，已经保存的密码和私钥无法解密。

查看会话和证书用 `remote.read`，维护会话和证书用 `remote.write`，连接终端和远程文件夹用 `remote.use`。管理员拥有这些权限。运维默认可以连接和维护，只读默认只能查看。仍保持内置默认权限的运维和只读角色，启动时会补上远程终端。

## 远程桌面

管理台的「远程桌面」用来连接 Windows 的远程桌面（RDP，默认端口 3389）。左侧保存主机，可以按名称、地址、用户名和域搜索。登录用账号和密码。域可以留空，表示这台电脑自己的账号；也可以写成 `CORP`，连接时会按 `CORP\用户名` 登录。

密码加密后保存，列表和连接结果里都不会出现。导出主机列表会带上密码，方便迁到另一台管理台；导入按名称新建或更新，不会删除文件里没有的主机。

连上之后，画面显示在页面里。点击画面后可以用键盘和鼠标，滚轮也能用。页面上有 Ctrl+Alt+Del，因为这个组合键到不了远程电脑。分辨率可以选 1280×720、1366×768、1600×900 或 1920×1080，下一次连接生效。按键按物理键位发送；要输入中文，先在 Windows 里打开输入法。

「全屏」把页面铺满浏览器窗口，标签和工具栏还在。「纯全屏」只留画面，并尽量进入浏览器全屏。工具栏收在屏幕顶部，平时只露出一条细线；鼠标移到顶部才展开，可以发 Ctrl+Alt+Del、上传、打开剪贴板，或退出纯全屏。鼠标离开后工具栏再收起。关掉最后一个会话也会退出纯全屏。

文字可以在本机和远程电脑之间复制粘贴。在画面里按 Ctrl+V 时，页面先把本机刚复制的文字送过去，再把这次按键发给远程电脑。远程电脑里复制的文字会写到本机剪贴板。浏览器不允许页面自动读写剪贴板时（常见于不是 HTTPS 的地址），点「剪贴板」，在对话框里查看远程复制的文字，或者把文字送过去。一段文字最多 1MB。只同步文字，图片和带格式的内容不同步。打开一条远程桌面时，会把本机这边的剪贴板状态告诉远程电脑（刚连上时是空的），远程电脑原来复制的内容可能因此被清掉。

传文件走的也是剪贴板：

- 上传：点「上传文件」或「上传文件夹」，也可以把文件、文件夹拖到画面上，或者在画面里按 Ctrl+V 粘贴本机复制的文件。文件先传到管理台所在的机器，然后出现在远程电脑的剪贴板里。在远程电脑里打开要放的位置，按 Ctrl+V，文件才真正传过去，文件夹里的目录结构会保留
- 下载：在远程电脑里选中文件或文件夹，按 Ctrl+C。页面上方会出现这批文件，点「下载」保存到本机。多个文件或文件夹会打成 zip，也可以只下载其中一项

单个文件的上限和电脑文件共用 `files.max_upload_mb`（默认 2GB）。一批最多 5000 个文件和文件夹，路径最长 259 个字符；Windows 不接受的字符会换成下划线。上传的文件暂存在数据目录的 `desktop-transfer` 下，一条会话最多暂存单个文件上限的 4 倍。远程电脑换了剪贴板内容、又上传了新的一批、或者会话断开时，暂存文件会删掉，程序启动时也会清空这个目录。还没在远程电脑里粘贴完之前，不要再上传下一批。上传和下载会写进运行日志，包含用户、会话、文件数量和大小。

只想保留画面和键鼠时，设置 `desktop.clipboard: false`（或 `APP_DESKTOP_CLIPBOARD=false`）关掉文字剪贴板，设置 `desktop.file_transfer: false`（或 `APP_DESKTOP_FILE_TRANSFER=false`）关掉文件上传和下载。两项互不影响，改完重新连接生效。

切到其他页面时，已经打开的桌面保持连接。默认空闲 15 分钟断开，单次最长 4 小时，同时最多 8 个会话。可以在配置的 `desktop` 段调整，或用 `APP_DESKTOP_ENABLED=false` 关闭。更换 JWT 密钥后，已经保存的密码无法解密。

Windows 需要允许远程桌面，账号要有远程登录权限。连接走 RDP 自己的加密。Windows 给出的证书是主机自己签的，这里不按网站证书去校验。

查看主机用 `desktop.read`，维护主机用 `desktop.write`，打开桌面、使用剪贴板和传文件用 `desktop.use`。管理员拥有这些权限。运维默认可以连接和维护，只读默认只能查看。仍保持内置默认权限的运维和只读角色，启动时会补上远程桌面。

## 在线终端

管理台的「在线终端」通过 WebSocket 连接本机 Shell，执行身份与进程相同。Linux 上启动 bash 或 sh；Windows 10 1809 及以上通过 ConPTY 启动 PowerShell，找不到时使用 cmd。页面先申请 30 秒内有效、只能使用一次的连接凭证，再升级连接，长期登录令牌不会出现在地址栏里。

默认空闲 15 分钟断开，单次最长 4 小时，同时最多 8 个会话。页面可以同时打开多个终端，每个终端是一次独立会话。可以在配置的 `shell` 段调整，或用 `APP_SHELL_ENABLED=false` 关闭。跨站页面不能连接。

会话的建立和断开会写进运行日志。用户在终端里提交的命令会同时写入运行日志和命令记录，内容包括登录用户、会话编号、来源地址和命令本身。命令记录保留 30 天，可在终端页面按用户和命令查询，有运行日志权限的账号也可以查询。方向键翻出的历史命令和 Tab 补全，按屏幕上实际提交的那一行记录。屏幕上是密码或口令提示时，随后输入的内容不会记录。直接敲下的按键、退格和粘贴会按最终提交的命令记录，而不是每个按键。

## 定时任务

管理台的「定时任务」按 cron 表达式执行，例如 `0 2 * * *` 表示每天 02:00。新建和编辑时可以用 cron 组件按分、时、日、月、周选择任意、间隔、范围或指定值，也可以直接填写表达式。也支持 `@hourly`、`@daily`、`@weekly`、`@monthly`、`@yearly`。月份可以用 `JAN` 到 `DEC`，星期可以用 `SUN` 到 `SAT`，`0` 和 `7` 都是周日。

任务可以是脚本，也可以是网络请求。网络请求支持 GET，以及 POST 的 JSON、Form、FormData、XML 和 Text。表单和 FormData 按 `key=value` 填写，发送时分别使用 `application/x-www-form-urlencoded` 和 `multipart/form-data`。JSON、XML、Text 会带上对应的 Content-Type。状态码在 200 到 299 之间算成功。

执行时间使用系统配置中的时区。超时最长 1 小时，执行记录默认保留 5 天（见「执行记录保留」）。任务还在跑时，下一次到点会被跳过，同一个任务不会并行执行。配置导入导出会带上这些任务。

执行记录在页面右侧抽屉里查询，可按任务、结果、触发方式、时间和关键字筛选。`GET /api/cron-runs` 支持 `jobId`、`success`（`true` 或 `false`）、`trigger`（`schedule` 或 `manual`）、`keyword`、`from`、`to`。日期写成 `YYYY-MM-DD`，按系统时区的自然日，结束日期当天包含在内。单个任务的记录接口接受除 `jobId` 以外的同样条件。

## 执行记录保留

定时任务和脚本的执行记录有最长保留时间，默认 5 天。在管理台「系统配置」里修改「执行记录保留（天）」和「执行记录超期后」，保存后立即生效；也可以在 `configs/application.yaml` 里设置初始值：

```yaml
history:
  run_retention_days: 5      # 最长保留天数
  run_expire_action: delete  # delete 删除；archive 移入存档表
```

页面上保存过的值优先于配置文件。

- `delete`：超期记录直接删除
- `archive`：超期记录移入 `cron_runs_archive`（定时任务）和 `script_runs_archive`（脚本）。存档表的列与原表相同，沿用原记录的编号，另有 `archived_at` 记录存档时间。移入和从原表删除在同一个事务里完成
- 存档表里的记录不在页面上显示，也不会自动清理，需要时直接查询数据库
- 每张表最多保留 5000 条。超出时最旧的记录即使没到期，也按同样方式删除或存档
- 每次任务或脚本执行完会处理一次，另外每小时处理一次
- 删除定时任务时会同时删除它还在保留期内的执行记录，已经存档的记录不受影响

从保留 30 天的旧版本升级后，超过 5 天的执行记录会在启动后的第一次清理中被删除。想留下这些记录，先在配置文件里把 `run_expire_action` 设为 `archive`，或把 `run_retention_days` 调大，再启动新版本。

## 监控导入导出

监控列表可以导出为 Excel，改完后再导入。

- 导出的是当前筛选结果，包含检测配置，也带上状态、最近结果和可用率
- 导入只新建和更新，不会删除表格里没有的监控
- 填了编号且本机存在这条监控时，按编号更新，名称也可以改
- 编号留空时按名称查找：只有一条同名监控就更新，没有就新建，有多条则必须补编号
- 从别的环境导入时先清空编号列，避免改到本机同编号的监控
- 分组不存在时会自动创建。通知渠道必须已经存在，多个名称用逗号或顿号分隔
- 导出的表格里有「说明」页，列出每一列怎么填

`GET /api/monitors/export` 下载 xlsx，加上 `template=1` 只下载表头。`POST /api/monitors/import` 使用 multipart 字段 `file`。

## 网络请求导入导出

监控列表可以单独导出、导入网络请求。表格只有四列：名称、分组、类型、地址。

- 只包含 HTTP/HTTPS 监控。导出时带上当前搜索词和状态
- 类型填 `http` 或 `https`。地址没写协议时按类型补上；两边不一致时以类型为准
- 按名称更新。没有同名监控就新建，使用默认检测间隔，请求方法为 GET
- 更新时不改检测间隔、超时、请求方法、请求头、请求体和通知渠道
- 分组不存在时自动创建，留空表示不分组。不会删除表格里没有的监控
- 同名监控有多条，或同名的不是网络请求时，整次导入不会写入
- 带编号、请求方法等列的完整监控表请走上面的监控导入

`GET /api/monitors/requests/export` 下载 xlsx，加上 `template=1` 只下载表头。`POST /api/monitors/requests/import` 使用 multipart 字段 `file`。

## 用户与角色

管理台的「用户与角色」用来分配谁能看、谁能改。首次启动会创建三个内置角色，并把原来的管理员账号放进「管理员」：

- 管理员：全部权限，包含系统配置、在线终端、远程终端、电脑文件、离线下载和账号管理
- 运维：管理监控、分组、通知、脚本、定时任务、系统服务、Docker、Kubernetes、电脑文件、离线下载和远程终端，可以查看系统配置。不能修改配置、打开在线终端或管理账号
- 只读：查看监控、主机、告警、通知、运行日志、Docker、Kubernetes、电脑文件、离线下载和远程终端

内置角色不能删除，管理员角色始终拥有全部权限。运维和只读的权限可以调整。也可以新建角色，勾选需要的权限。一个用户可以同时拥有多个角色，能做的事是这些角色的并集。

至少保留一个启用的、可以管理用户与角色的账号。不能删除或停用当前登录账号。用户名以字母开头，2 到 32 位。修改密码后，已经发出的登录令牌在过期前仍然有效。

`security.username` 和 `security.password`（或环境变量 `APP_ADMIN_USERNAME` / `APP_ADMIN_PASSWORD`）只用于创建第一个管理员。如果系统配置里已经保存过密码，会继续使用那份密码。之后在页面上修改这个账号的密码，启动提示也会跟着更新。

没有对应权限时，菜单里不显示入口，直接调用接口返回 `{"code":403,...}`。

管理员角色会在启动时同步全部权限。已经存在的运维、只读角色如果仍是某一次内置默认权限（加入容器管理之前、加入电脑文件之前、加入离线下载之前，或加入远程终端之前），启动时会更新为当前默认权限；权限已经被改过的角色保持原样，需要在「用户与角色」里另行勾选。

## 数据库支持

默认 SQLite（`data/app.db`，WAL）。`database.driver` 还支持 `mysql`、`postgres`（也可以写 `pgsql`）和 `sqlserver`，连接串用 `database.dsn` / `APP_DATABASE_DSN` 注入：

```bash
# MySQL：需要 parseTime=True，字符集用 utf8mb4
APP_DATABASE_DRIVER=mysql
APP_DATABASE_DSN='nwatch:密码@tcp(127.0.0.1:3306)/nwatch?charset=utf8mb4&parseTime=True&loc=Local'

# PostgreSQL
APP_DATABASE_DRIVER=postgres
APP_DATABASE_DSN='host=127.0.0.1 port=5432 user=nwatch password=密码 dbname=nwatch sslmode=disable'
```

数据库和账号需要事先建好，表在启动时自动创建。SQLite、MySQL 8.0 和 PostgreSQL 16 跑过同一套测试，包括执行记录的删除和存档；SQL Server 只实现了连接，没有验证（见 `docs/decisions.md` D9）。

使用 MySQL 或 PostgreSQL 时有两点不同：

- 管理台的数据库备份和每日自动备份只适用于 SQLite，请改用 `mysqldump`、`pg_dump`
- PostgreSQL 的关键字搜索区分大小写，SQLite 和 MySQL 不区分

## 测试

```bash
gofmt -l internal tests cmd web | grep . && exit 1 || true
go vet ./...
go test ./...
cd web && npm run build
```

集成测试位于 `tests/`，通过完整装配的业务模块走 HTTP 验证行为。

测试默认使用临时 SQLite 文件。要在 MySQL 或 PostgreSQL 上跑同一套测试，设置下面两个环境变量。每个测试会新建一个独立的数据库（MySQL）或 schema（PostgreSQL），结束后删除，所以账号需要有建库或建 schema 的权限：

```bash
NWATCH_TEST_DB_DRIVER=mysql \
NWATCH_TEST_DB_DSN='nwatch:密码@tcp(127.0.0.1:3306)/nwatch_test?charset=utf8mb4&parseTime=True&loc=Local' \
go test ./...

NWATCH_TEST_DB_DRIVER=postgres \
NWATCH_TEST_DB_DSN='host=127.0.0.1 user=nwatch password=密码 dbname=nwatch_test sslmode=disable' \
go test ./...
```
