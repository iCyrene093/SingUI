# SingUI

SingUI 是轻量的 sing-box 单机管理面板，支持流量监控、用户与订阅管理、路由和 DNS 配置。当前版本 **0.0.3alpha**，建议先在测试环境使用。

## 一键安装

在 Linux 服务器的交互终端中执行以下命令即可安装或升级。需要 curl 和 root、sudo 或 doas 权限。

```sh
curl -fsSL https://raw.githubusercontent.com/iCyrene093/SingUI/main/install.sh | sh
```

每次执行都会获取最新安装脚本，默认只安装 GitHub 标记为 Latest 的正式发行版。

首次安装时，按提示输入已解析到本机的域名，保持公网 TCP 80 可达且空闲。脚本会自动申请并续期 HTTPS 证书。指定域名即同意 [Let’s Encrypt 服务条款](https://letsencrypt.org/repository/)。

无域名可回车选择 SSH 转发。**不推荐 IP 直连**，HTTP 明文传输会让密码、会话和配置面临被截获或篡改的风险。

首次安装会备份并复用已有 sing-box 和配置。仅在未找到内核时下载最新正式版。请保存终端输出的随机端口、管理地址和初始密码。

## 卸载

```sh
sudo /usr/local/sbin/singui-uninstall
```

按提示恢复安装前的版本和配置，或保留当前内核与生效配置，作为独立服务运行。已是 root 时可省略 `sudo`。

[系统支持与使用指南](docs/guide.md) · [离线预览](https://github.com/iCyrene093/SingUI/releases/download/v0.0.3alpha/SingUI-preview.html) · [下载与更新](https://github.com/iCyrene093/SingUI/releases) · [GPL-3.0-or-later](LICENSE)
