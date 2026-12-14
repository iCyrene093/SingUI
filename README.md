# SingUI

SingUI 是轻量的 sing-box 管理面板，支持多节点管理、端口转发、用户配额与自动重置、订阅、路由和 DNS 配置。当前版本 **0.1.2alpha**，建议先在测试环境使用。

## 一键安装

在 Linux 服务器的交互终端中执行以下命令即可安装或升级。需要 curl 和 root、sudo 或 doas 权限。

```sh
curl -fsSL https://raw.githubusercontent.com/iCyrene093/SingUI/main/install.sh | sh
```

每次执行都会获取最新安装脚本，默认只安装 GitHub 标记为 Latest 的正式发行版。

输入域名后，SingUI 优先复用本机已有的有效证书，由原工具续期，更新后无需重启面板。未找到可用证书时，脚本会通过 Certbot 自动申请和续期。此时需将域名解析到本机，保持公网 TCP 80 可达且空闲，并同意 [Let’s Encrypt 服务条款](https://letsencrypt.org/repository/)。

无域名可回车选择 SSH 转发。**不推荐 IP 直连**，HTTP 明文传输会让密码、会话和配置面临被截获或篡改的风险。

首次安装会备份并复用已有 sing-box 和配置。仅在未找到内核时下载最新正式版。请保存终端输出的管理地址和初始密码。首次登录使用 `admin`，可在「面板设置 → 账户安全」修改用户名和密码。

## 多节点管理

在受管面板的「面板设置」创建 API 令牌，再到管理端的「节点管理」添加 HTTPS 地址和令牌。选用配置权限可直接管理远程入站、用户和网络设置。[查看权限和批量操作说明](docs/guide.md#节点和接口)

## 卸载

```sh
sudo /usr/local/sbin/singui-uninstall
```

按提示恢复安装前的版本和配置，或保留当前内核与生效配置，作为独立服务运行。已是 root 时可省略 `sudo`。

[系统支持与使用指南](docs/guide.md) · [功能对照](docs/feature-matrix.md) · [离线预览](https://github.com/iCyrene093/SingUI/releases/download/v0.1.2alpha/SingUI-preview.html) · [下载与更新](https://github.com/iCyrene093/SingUI/releases) · [GPL-3.0-or-later](LICENSE)
