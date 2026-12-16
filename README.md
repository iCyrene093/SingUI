# SingUI

SingUI 是轻量的 sing-box 管理面板，支持多节点管理、端口转发、用户配额与自动重置、订阅、路由和 DNS 配置。当前版本 **0.2.4alpha**，建议先在测试环境使用。

## 一键安装

在 Linux 服务器的交互终端中执行以下命令即可安装或升级。需要 curl 和 root、sudo 或 doas 权限。

```sh
curl -fsSL https://raw.githubusercontent.com/iCyrene093/SingUI/main/install.sh | sh
```

安装为远程管理的子节点时，使用以下命令。

```sh
curl -fsSL https://raw.githubusercontent.com/iCyrene093/SingUI/main/install.sh | sh -s -- client-only
```

两条命令都默认安装 GitHub Latest 正式版。子节点安装完成后，请保存终端显示的 HTTPS 地址和 API Key。密钥长期有效，仅显示一次。请在管理端的「节点管理」中添加地址和密钥。子节点不提供独立登录页面。

输入域名或留空使用公网 IP。安装器优先复用有效证书，未找到时自动申请、部署和续期。自动签发需要公网 TCP 80 可达且空闲，并同意 [Let’s Encrypt 服务条款](https://letsencrypt.org/repository/)。请放行安装后显示的 HTTPS 端口。复用证书由原工具续期，SingUI 自动同步。

首次安装会备份并复用已有 sing-box 和配置。仅在未找到内核时下载最新正式版。完整面板请保存终端输出的管理地址和初始密码。首次登录使用 `admin`，可在「面板设置 → 账户安全」修改用户名和密码。

## 命令行管理

安装或升级后，直接执行 `singui` 查看命令列表。完整面板和子节点均可在服务器终端更换 HTTPS 访问地址。

```sh
sudo singui domain
```

输入域名后，可选择已有证书、指定证书路径或由 Certbot 自动申请。域名留空并确认公网 IP 后，自动签发、部署和续期 IP 证书。切换会短暂重启服务，保留端口、子目录、账户和密钥。[查看切换说明](docs/guide.md#更换面板访问地址)

## 在线更新

从 v0.2.1alpha 起，在「面板设置」或「核心管理」点击「检查更新」，核对版本和变更后确认安装。远程更新可在「节点管理 → 查看详情」操作，需要配置权限。更新会短暂中断连接，保留 sing-box 版本、配置和 API Key。

旧版面板和子节点请先分别在各自服务器上执行一次上方安装命令。[查看更新说明](docs/guide.md#在线更新)

## 多节点管理

在受管面板的「面板设置」创建 API 令牌，再到管理端的「节点管理」添加 HTTPS 地址和令牌。选用配置权限可直接管理远程入站、用户和网络设置。[查看权限和批量操作说明](docs/guide.md#节点和接口)

在子节点终端运行以下命令管理 API Key，无需登录 Web 面板或重启服务。两条命令可独立使用。

```sh
# 撤销当前密钥，停用远程管理
sudo singui apikey remove

# 生成新密钥并立即替换旧密钥
sudo singui apikey regenerate
```

撤销密钥不会中断入站和订阅。重新生成后，请保存终端显示的新密钥并更新管理端。已是 root 时可省略 `sudo`。

## 外部节点

在「用户管理 → 添加或编辑用户 → 附加外部节点」粘贴 `vless://` 等分享链接，每行一个。点击「检查链接」查看解析结果，保存后刷新订阅即可使用。支持仅用外部节点生成订阅。[查看支持的协议和格式](docs/guide.md#外部节点)

## Clash 订阅规则

在「订阅管理 → Clash 订阅规则」选用开源规则集，或导入 Clash 配置、规则文件和纯文本列表。保存后，客户端刷新订阅即可生效。[查看规则示例与导入说明](docs/guide.md#clash-订阅规则)

## 卸载

```sh
sudo singui uninstall
```

按提示恢复安装前的版本和配置，或保留当前内核与生效配置，作为独立服务运行。已是 root 时可省略 `sudo`。

[系统支持与使用指南](docs/guide.md) · [功能对照](docs/feature-matrix.md) · [离线预览](https://github.com/iCyrene093/SingUI/releases/download/v0.2.4alpha/SingUI-preview.html) · [下载与更新](https://github.com/iCyrene093/SingUI/releases) · [GPL-3.0-or-later](LICENSE)
