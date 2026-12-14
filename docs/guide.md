# SingUI 使用指南

SingUI 使用 Go、SQLite 和嵌入式 React 界面，运行时无需 Node.js 或外部数据库。安装版由面板管理独立的 sing-box 子进程，手动运行时也可使用内置的 1.14.9 内核。

## 系统支持

使用 [一键安装](../README.md#一键安装) 前请准备 curl、CA 证书、tar、gzip、sha256sum 和可执行的临时目录。面板为静态链接的 Linux 程序，提供 amd64、arm64、ARMv7、386 和 riscv64 安装包。复用的外部内核仍须兼容本机系统。

安装脚本支持 systemd、OpenRC、使用 `/var/service` 的 runit，以及提供 update-rc.d 和 start-stop-daemon 的 SysVinit。脚本会尝试通过 apt、dnf、yum、apk、pacman、zypper 或 xbps-install 补齐依赖。其他发行版可预装 Python 3.6+、curl 和账户管理工具。域名模式需要 systemd 定时器或 cron。仅在需要 SingUI 签发和管理证书时安装 Certbot。极简容器没有服务管理器时请手动运行。

## 安装与升级

安装和升级都使用 [README 中的固定命令](../README.md#一键安装)。脚本从 `main` 分支获取，默认只安装 GitHub 标记为 Latest 的正式发行版。是否为预发布版以 GitHub 的发布状态为准。即使标签带有 `alpha`，只要该版本作为正式发行版发布并标记为 Latest，就可以自动安装。找不到正式发行版时，安装会停止。

如需指定版本（含预发布版），将完整标签作为安装脚本的第一个选项传入，例如 `sh install.sh --version v0.0.2alpha`。脚本会使用同一标签下的安装包和 SHA-256 清单。此选项仅指定 SingUI 面板版本，不改变已有 sing-box 内核的复用策略。

在终端按提示选择访问方式。

- **域名 HTTPS** 是推荐方式。输入域名后自动检测并复用本机证书。面板证书保护管理和订阅入口，代理入站的证书需另行配置。
- **仅本机访问** 是无域名时的默认选项。按安装提示使用 SSH 转发，在本机打开面板。
- **IP 直连** 需要明确确认。不推荐使用，HTTP 明文传输会让管理员密码、会话、订阅和配置面临被截获或篡改的风险。请只允许可信网络访问。

首次安装随机选择 10000–59999 之间的端口，生成 128 位随机管理路径和管理员初始密码。脚本不会修改防火墙。登录后请修改初始密码。

也可以从 [GitHub Releases](https://github.com/iCyrene093/SingUI/releases) 下载对应架构的自解压包，核对同版本的 SHA256SUMS 后执行。以下示例适用于 x86_64，选一条执行即可。

```sh
sudo sh SingUI-linux-amd64.run
sudo sh SingUI-linux-amd64.run --domain panel.example.com --email admin@example.com
sudo sh SingUI-linux-amd64.run --domain panel.example.com --tls-cert /etc/ssl/panel/fullchain.pem --tls-key /etc/ssl/panel/privkey.pem
sudo sh SingUI-linux-amd64.run --local --core /usr/local/bin/sing-box --config /etc/sing-box
```

### HTTPS 证书

- **复用已有证书。** 安装器会检查 Certbot 的 `/etc/letsencrypt/live/*`、acme.sh 的 `/root/.acme.sh` 和 `/etc/acme.sh`，以及 `/root/cert`、`/etc/nginx/ssl`、`/etc/ssl/certs` 和宝塔面板的常见证书布局。支持多域名、通配符和带编号的证书目录。优先选择明确包含该域名的证书，同等条件下选择到期更晚的证书。
- **指定其他路径。** 同时传入 `--tls-cert` 和 `--tls-key`，使用完整 PEM 证书链和未加密私钥的绝对路径。文件和所在目录应归 root 所有，其他用户不可写。安装器会检查域名、有效期、系统信任链和私钥。指定的证书校验失败时会停止安装，不会另行申请。
- **自动签发。** 自动检测未找到可用证书时，SingUI 使用 Certbot standalone 申请并续期。请将域名 A 记录及已有的 AAAA 记录正确解析到服务器，保持公网 TCP 80 可达且空闲。使用自动签发即同意 [Let’s Encrypt 服务条款](https://letsencrypt.org/repository/)。
- **续期和热加载。** 复用证书时，请保留原工具的续期任务。SingUI 不修改原始证书和私钥权限，也不需要为复用额外开放 80 端口。Certbot 部署钩子可在续期后立即同步，外部证书另有每 15 分钟一次的同步检查。校验通过后，面板自动切换证书，新连接会使用新证书，无需重启。文件更新不完整或校验失败时继续使用上一次有效的副本。

### 已安装的 sing-box

安装时先定位原服务及其运行参数，查找常用路径下的程序和配置。可用 `--core` 和可重复的 `--config` 指定绝对路径，支持单文件和包含多个 JSON 文件的目录。已安装的程序须为 root 持有、其他用户不可写的可执行正式版。脚本复用该版本的副本，不会替换原程序。仅在本地没有内核时，才从 SagerNet/sing-box 获取最新正式版并核对 SHA-256 和版本号。

原程序、配置副本和服务状态保存在 `/var/backups/singui/before-*`。检测到已启用或运行中的独立服务时，接管需输入 `YES`，会短暂中断连接。无人值守部署可用 `--takeover` 明确授权。自动部署优先使用 `--local` 或 `--domain`。IP 直连的非交互参数为 `--ip 服务器IP --accept-http-risk`。

- 导入时按文件名合并配置，面板采用实际选中的内核校验，在接管前检查兼容性。配置或权限不兼容时不会强制换成新版。证书、密钥、规则集等外部文件仍需由系统维护，确保运行账户 singui 可访问，且自行备份。
- 可完整映射的入站和用户可直接编辑。高级入站、复杂路由及其余选项按原生格式保留，可在「核心管理」查看。原生规则在面板规则前执行，原生入站不参与用户配额和订阅管理。导入后以面板数据库为准，原文件不再同步。
- 1.10–1.11 使用旧式 DNS 地址，1.10 采用旧式路由出站，1.12 支持过渡期配置，1.13 及之后使用新版 DNS 服务器。无法安全转换的配置需要手工调整。1.10–1.13 不提供本面板使用的连接计量 API，兼容模式保留用户到期控制，禁用流量配额、连接统计和在线人数。完整计量建议使用官方 1.14.9。
- 重新执行新版安装命令可升级面板。保留现有内核版本、访问方式、端口、管理路径、账号和数据库，不会重新导入旧文件。升级前请另行备份数据库。

## 卸载与恢复

```sh
sudo /usr/local/sbin/singui-uninstall
```

指定 `--restore` 可直接恢复安装前的程序、配置、服务运行和自启动状态。若安装前没有内核，卸载后也不留运行中的内核。备份有完整性校验。来自 0.0.1alpha 的旧安装没有接管前的快照，只能保留当前内核或通过已有的外部备份恢复。

指定 `--keep` 会导出卸载时生效的原生配置，保留当前内核版本并配置独立服务。默认位置为 `/opt/sing-box-standalone/config.json`。停止状态的内核保持停止，已禁用或过期的用户不会出现在生效配置中。卸载后面板订阅、流量配额和到期检查均停止。

面板数据归档在 `/var/backups/singui/removed-*`，包括配置和凭据。请保护或妥善清理备份。卸载不会删除系统的 Certbot 账户、证书或共享依赖。

## 运行与维护

程序在 `/opt/singui/current`，数据库在 `/var/lib/singui/singui.db`，安装记录在 `/etc/singui`。证书来源记录在 `/etc/singui/tls-source.json`。systemd 使用 `singui-renew.timer`，其他系统使用 cron 或周期任务，请确保调度服务运行。SingUI 自行签发的证书在 systemd 下每天检查两次续期。

```sh
sudo systemctl status singui
sudo journalctl -u singui -n 100
sudo systemctl list-timers singui-renew.timer
# 立即从记录的来源同步证书
sudo python3 -I /opt/singui/current/installer.py sync-tls
# 仅对 SingUI 自行签发的证书测试续期
sudo certbot renew --dry-run --cert-name singui-panel.example.com
```

## Telegram 通知与管理

在 @BotFather 创建专用机器人并向它发送 /start，获取自己的 Telegram 数字用户 ID。进入「面板设置 → Telegram 机器人」，填入令牌和管理员私聊 ID，保存后可发送测试通知。服务器需可访问 api.telegram.org，机器人使用长轮询，请勿与 webhook 或其他机器人客户端共用。无需公开额外端口。

支持面板上线、配置变更、内核状态、用户到期及流量超额通知。定时报告可选择仅事件、每 1 小时、6 小时或 24 小时。发送失败会写入系统日志，消息队列不跨进程重启保存。令牌仅保存在本机数据库，不在面板接口和导出的配置备份中回显。保护好数据库及其备份。

| 私聊命令 | 功能 |
| --- | --- |
| `/help`、`/status` | 查看帮助和状态 |
| `/users`、`/inbounds` | 查询用户、入站和流量 |
| `/on`、`/stop yes`、`/restart yes` | 启动、停止或重启内核 |
| `/enable 用户名`、`/disable 用户名` | 启停指定用户 |
| `/in_on 入站名`、`/in_off 入站名` | 启停指定入站 |

写操作需要单独打开「允许远程管理」。只接受管理员本人发送的私聊，忽略群组、其他账号、重复更新及超过两分钟的旧指令。请确保系统时间准确。服务完全离线时无法发送通知。如需撤销令牌，请在 @BotFather 撤销后更新面板设置。

## 手动运行与演示


解压对应架构的 tar.gz 安装包。选择一个空的、仅管理员可读写的工作目录，以普通用户运行。请勿在其他 sing-box 实例的数据目录中启动。

```sh
chmod +x singui
./singui
```

本机打开 http://127.0.0.1:3000 。初始用户名为 `admin`，初始随机密码在第一次启动时打印一次。也可以在首次启动前通过 `SINGUI_PASSWORD` 指定 12 至 72 字节的密码。已有数据库不会被该变量覆盖。首次登录后，在「面板设置」修改密码。修改会让其他会话失效。

- `-core /absolute/path/to/sing-box` 使用指定的官方正式版程序。不指定时使用内置版本。
- `-base-path /private` 设置单段管理子目录。所有页面、静态资源、API 和订阅都使用该目录。用 `-tls-cert` 和 `-tls-key` 提供证书链与私钥，`-domain` 设置初始节点域名。
- `-listen` 指定面板 HTTP 监听地址，默认仅监听本机。远程访问请使用 SSH 转发或受限的 HTTPS 反向代理。代理应覆盖 X-Forwarded-Proto 并保留根路径。切勿直接在公网使用明文 HTTP。
- `-db` 指定 SQLite 文件，默认在当前目录创建 singui.db。内核还会在当前工作目录维护 cache.db。
- `-demo` 进入独立演示模式。无需登录，使用模拟数据，不启动内核，不读写正式数据库，重启清空演示变更。不要放入真实凭据或公开演示端口。
- Ctrl+C 或 SIGTERM 会正常关闭服务并保存计量数据。

## 管理流程

1. 在「面板设置」填写客户端可访问的节点域名或 IP。默认值 127.0.0.1 仅供本机使用。可另外指定 HTTPS 订阅地址。对外提供订阅时仅转发管理子目录内的 sub/ 路径，设置自定义订阅地址时应填入包含前缀的完整基地址。默认的订阅 URL 会包含随机目录，请不要将目录当作身份验证手段，关闭该路径的访问日志，并将管理界面限制在可信网络内。
2. 新建入站。支持 VLESS、VMess、Hysteria2、TUIC、Trojan、AnyTLS、Shadowsocks、Mixed、SOCKS、HTTP。可在创建时添加首个用户。监听地址 :: 通常绑定所有接口，请根据用途收窄监听范围。明文协议仅用于可信网络。使用 TLS 时需提前部署可信证书和私钥，并让进程具有读取权限。低端口可能需要额外的绑定权限。
3. 在「用户管理」选择一个或多个入站，设置总流量上限及到期日。配额按 1024³ 字节计，0 表示不限，到期日包含当日并按 UTC 结算。没有有效用户的入站不会开启监听。同一面板内入站端口不可重复。
4. 在「订阅管理」查看二维码、复制单节点或订阅链接。默认返回 sing-box 出站与选择器，客户端按需要提供本地入站。另提供 Clash/Mihomo、原始链接与 Base64 格式，具体协议支持取决于客户端。重置订阅地址会撤销旧地址，已下载的连接凭据需在用户编辑中另行重置。任何拿到有效订阅链接的人都能下载配置。
5. 在「出站管理」「路由规则」「DNS 设置」管理分流。规则按从上到下的顺序匹配。支持 direct、SOCKS、HTTP、Shadowsocks、VLESS、VMess、Trojan、AnyTLS、TUIC、Hysteria2、selector、urltest 出站。DNS 支持系统、UDP、TCP、TLS、HTTPS。高级 JSON 应符合运行中的 sing-box 版本，保存时校验。更换已被引用的标识前先更新依赖。
6. 在「核心管理」查看实际生成的内核配置并启停或重启。涉及运行配置的变更会重载内核，现有连接会中断。新配置构建失败时继续运行旧配置，启动失败时尝试回滚。只改面板名称、订阅地址等元数据会保留原有连接。运行状态异常时查看「系统日志」。Ctrl/⌘ + K 搜索功能、用户或入站。

## 数据与安全

- 管理员密码使用 bcrypt，登录使用有时限的 HttpOnly、SameSite 会话和按来源 IP 的速率限制。反向代理后的登录请求可能共享限额。默认会话有效期 12 小时。数据库、备份、二维码、配置和日志可能包含敏感信息，仅授权可信管理员访问，避免记录令牌。仅恢复可信来源的备份，面板有权修改本机的服务和网络配置。
- 仪表盘的 CPU 和内存来自 Linux /proc，流量来自内核转发的 TCP/UDP 数据，排除网络封装开销。在线用户表示有活动连接的用户。图表保存近 7 天的分钟采样，页面每 5 秒刷新。日志窗口保留最近 500 条，重启清空。
- 每 2 秒检查配额与到期状态，超过上限时会有一个采样周期及重载耗时的偏差。流量约每 10 秒写入一次，非正常退出可能损失最后一段数据。用户和入站的流量统计可独立清零。
- 面板导出的 JSON 备份含配置和连接凭据，不含管理员密码、统计、TLS 证书文件。完整迁移应在停机后另行备份数据库及其关联文件、证书和密钥。请加密保存。
- 本版先覆盖单机核心工作流。多节点、第三方 VPN 集成、设备/IP 限制、开放 API 令牌、多语言、PWA、PostgreSQL 及非原生协议适配留待后续。

## 从源码构建

在 Linux 安装 Go 1.26.11 或兼容版本、GCC、GNU Make、Node.js 24 和 npm。SQLite 使用 CGO，构建发行包还需要静态 C 运行库。构建时需要能访问 npm 和 Go 模块源。

```sh
make build
./singui
```

`make build` 安装前端依赖，完成类型检查、静态资源打包和 Go 编译。前端开发时可分别运行 `./singui -demo -listen 127.0.0.1:3300` 和 `npm run dev`。

`make release` 还需要 zip、GNU tar 与 gzip。安装包、源码压缩包、离线只读预览和 SHA-256 校验清单会生成在 `release/` 目录。下载 `SingUI-preview.html` 后，直接用浏览器打开即可查看演示数据。

## 发布说明

GitHub Release 正文只记录本次新增、修复和兼容性变化。安装、升级和卸载指引统一维护在 README 和本指南中。发布工作流向对应版本的草稿上传附件，保留草稿正文。

## 许可

SingUI 按 GPL-3.0-or-later 提供。使用的 sing-box 依赖由其原作者维护，参见 LICENSE.sing-box。SingUI 与上游项目不存在官方关联。随附的第三方许可声明见 THIRD_PARTY.txt。
