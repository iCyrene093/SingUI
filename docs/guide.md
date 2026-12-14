# SingUI 使用指南

SingUI 是独立开发的单机管理面板。Go 管理服务使用 SQLite WAL。React 19、TypeScript、Vite 构建的界面、字体和图标均嵌入可执行文件，运行时无需 Node.js 和外部数据库。安装版自动下载并管理官方 sing-box 子进程，独立运行也可使用内置的 1.14.9 内核。

## 一键安装与升级

目标环境为使用 systemd 的 Linux x86_64，建议 Debian 12+ 或 Ubuntu 22.04+，需要 glibc 2.34+。首次安装会创建 singui 系统账户、服务和数据目录。脚本使用 apt 安装缺失的 Python 3、curl、OpenSSL、flock 等工具。指定域名时还需要 Certbot。从 [GitHub Releases](https://github.com/iCyrene093/SingUI/releases) 下载安装包，并用同一版本的 SHA256SUMS 核对。也可以直接按 [README](../README.md#一键安装) 的命令自动下载并校验。

先将域名的 A 记录指向服务器。如有 AAAA 记录，也需指向可访问的服务器。请保持公网 TCP 80 可达且空闲，供 HTTP-01 签发及续期。指定域名表示同意 [Let’s Encrypt 服务条款](https://letsencrypt.org/repository/)。把示例值换成自己的域名和邮箱，邮箱可选。

```sh
sudo bash SingUI-linux-amd64.run --domain panel.example.com --email admin@example.com
```

也可解压 `SingUI-linux-amd64.tar.gz` 后在同目录执行 `sudo bash install.sh --domain panel.example.com`。脚本使用本地随包提供的面板程序，无需连接代码仓库。首次运行随机选择空闲的 10000–59999 端口，生成 128 位随机管理路径与初始密码，输出完整 URL、管理员 admin 和初始密码。请妥善记录并在登录后修改密码。防火墙请按需放行打印出的面板 TCP 端口，建议只允许可信来源。安装脚本不会修改防火墙。

没有域名时执行 `sudo bash SingUI-linux-amd64.run`。面板只在 127.0.0.1 提供 HTTP，按脚本打印的命令使用 SSH 转发。初次安装时选择访问模式，升级时保持原域名或本机模式。已有手动安装的用户需先备份并停用旧服务，再迁移配置，脚本不会扫描其他目录中的数据库。

### 运行与维护

- 执行新版安装包可升级，保留原端口、路径、账户与业务数据库。每次安装和升级均从 SagerNet/sing-box 的 GitHub Releases 获取最新正式版，检查发布标记、SHA-256 摘要和程序版本。校验失败则停止。若服务切换后健康检查失败，升级流程会尝试回滚程序目录。升级前请单独备份数据。
- 服务通过 systemd 自动启动。程序在 `/opt/singui/current`，旧版本保留在 `/opt/singui/releases`。数据库位于 `/var/lib/singui/singui.db`，安装记录在 `/etc/singui/install.conf`。首次启动成功后删除临时密码文件。服务日志可能含敏感信息。
- 证书由 Certbot standalone 签发，`singui-renew.timer` 每天检查两次，实际时间有随机偏移。续期成功后部署钩子校验证书和私钥并切换 `/etc/singui/tls`。面板在后续 TLS 握手时加载新证书，无需手动重启。自动 HTTPS 适用于面板及其订阅入口，代理入站的 TLS 配置另行管理。
- 独立内核通过随机密钥保护的本机 gRPC 接口传递连接事件，面板只使用本机回环地址。内核退出或计量断开时自动尝试恢复。内核与面板的控制接口需兼容。当前实测官方 1.14.9，未来正式版如有接口变更可能需要同步更新面板。
- 以下检查命令中的域名需替换为实际域名。最后一项用签发机构的测试环境验证续期条件。

```sh
sudo systemctl status singui
sudo journalctl -u singui -n 100
sudo systemctl list-timers singui-renew.timer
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


Linux amd64 安装包需要 glibc 2.34 或更新版本。选择一个空的、仅管理员可读写的工作目录，以普通用户运行。请勿在其他 sing-box 实例的数据目录中启动。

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
5. 在「出站管理」「路由规则」「DNS 设置」管理分流。规则按从上到下的顺序匹配。支持 direct、SOCKS、HTTP、Shadowsocks、VLESS、VMess、Trojan、AnyTLS、TUIC、Hysteria2、selector、urltest 出站。DNS 支持系统、UDP、TCP、TLS、HTTPS。高级 JSON 采用 sing-box 1.14 格式，保存时校验。更换已被引用的标识前先更新依赖。
6. 在「核心管理」查看实际生成的内核配置并启停或重启。涉及运行配置的变更会重载内核，现有连接会中断。新配置构建失败时继续运行旧配置，启动失败时尝试回滚。只改面板名称、订阅地址等元数据会保留原有连接。运行状态异常时查看「系统日志」。Ctrl/⌘ + K 搜索功能、用户或入站。

## 数据与安全

- 管理员密码使用 bcrypt，登录使用有时限的 HttpOnly、SameSite 会话和按来源 IP 的速率限制。反向代理后的登录请求可能共享限额。默认会话有效期 12 小时。数据库、备份、二维码、配置和日志可能包含敏感信息，仅授权可信管理员访问，避免记录令牌。仅恢复可信来源的备份，面板有权修改本机的服务和网络配置。
- 仪表盘的 CPU 和内存来自 Linux /proc，流量来自内核转发的 TCP/UDP 数据，排除网络封装开销。在线用户表示有活动连接的用户。图表保存近 7 天的分钟采样，页面每 5 秒刷新。日志窗口保留最近 500 条，重启清空。
- 每 2 秒检查配额与到期状态，超过上限时会有一个采样周期及重载耗时的偏差。流量约每 10 秒写入一次，非正常退出可能损失最后一段数据。用户和入站的流量统计可独立清零。
- 面板导出的 JSON 备份含配置和连接凭据，不含管理员密码、统计、TLS 证书文件。完整迁移应在停机后另行备份数据库及其关联文件、证书和密钥。请加密保存。
- 本版先覆盖单机核心工作流。多节点、第三方 VPN 集成、设备/IP 限制、开放 API 令牌、多语言、PWA、PostgreSQL 及非原生协议适配留待后续。

## 从源码构建

在 Linux 安装 Go 1.26.11 或兼容版本、GCC、GNU Make、Node.js 24 和 npm。SQLite 使用 CGO。构建时需要能访问 npm 和 Go 模块源。

```sh
make build
./singui
```

`make build` 安装前端依赖，完成类型检查、静态资源打包和 Go 编译。前端开发时可分别运行 `./singui -demo -listen 127.0.0.1:3300` 和 `npm run dev`。

`make release` 还需要 zip、GNU tar 与 gzip。安装包、源码压缩包、离线只读预览和 SHA-256 校验清单会生成在 `release/` 目录。下载 `SingUI-preview.html` 后，直接用浏览器打开即可查看演示数据。

## 许可

SingUI 按 GPL-3.0-or-later 提供。使用的 sing-box 依赖由其原作者维护，参见 LICENSE.sing-box。SingUI 与上游项目不存在官方关联。随附的第三方许可声明见 THIRD_PARTY.txt。
