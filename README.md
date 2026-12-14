# SingUI

SingUI 是一个轻量的 sing-box 单机管理面板，用于监控流量、管理入站与用户、分发订阅。当前版本 **0.0.1alpha**，建议在测试环境使用。

## 一键安装

需要 Linux x86_64 和 systemd，推荐 Debian 12+ 或 Ubuntu 22.04+。将 `panel.example.com` 换成已解析到服务器的域名，并保持公网 TCP 80 端口可达且空闲。

```bash
curl -fsSL https://raw.githubusercontent.com/iCyrene093/SingUI/v0.0.1alpha/install.sh -o singui-install.sh &&
  sudo bash singui-install.sh --domain panel.example.com
```

脚本从 GitHub 下载并校验安装包，同时安装 sing-box 最新正式版。指定域名即同意 [Let’s Encrypt 服务条款](https://letsencrypt.org/repository/)，脚本会自动申请并续期 HTTPS 证书。

首次安装会生成随机端口和管理路径。请保存终端输出的面板地址和管理员凭据，放行对应端口，登录后修改初始密码。

没有域名时，去掉 `--domain panel.example.com`，面板仅监听本机，可通过 SSH 转发访问。

## 功能

- 实时监控、流量统计、用户配额与到期管理
- 入站与出站配置、订阅链接与二维码、路由规则和 DNS
- 内核管理、日志、配置备份与恢复、Telegram 通知和远程管理

[使用指南](docs/guide.md) · [离线预览](https://github.com/iCyrene093/SingUI/releases/download/v0.0.1alpha/SingUI-preview.html) · [下载与更新](https://github.com/iCyrene093/SingUI/releases) · [GPL-3.0-or-later](LICENSE)
