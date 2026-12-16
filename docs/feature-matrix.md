# SingUI 0.2.4alpha 功能对照

参考 [3x-ui v3.12.0](https://github.com/MHSanaei/3x-ui/blob/v3.12.0/docs/public/openapi.json) 的 211 条路径。下表按上游路径顺序归类，同一项可对应多条路径。接口以 SingUI 的数据模型为准，现有 3x-ui 客户端需要适配。

| 能力 | 上游路径数 | SingUI 对应功能与差异 |
| --- | ---: | --- |
| 登录与退出 | 3 | 面板使用 HttpOnly 会话，写请求校验自定义头。跨站保护使用同源限制与 SameSite。 |
| 上游推广 | 1 | 按确认省略。 |
| 两步验证 | 1 | 密码验证成功后再请求 TOTP 或恢复码。 |
| 入站一览 | 4 | 入站管理可搜索协议、名称和端口，显示在线用户与流量。 |
| AmneziaWG | 1 | 按确认不引入外部内核。 |
| 节点分享 | 1 | 按用户查看、复制节点或下载订阅，不提供全员明文链接汇总。 |
| 入站编辑与排序 | 8 | 支持开关、删除、流量清零，订阅管理可调整入站顺序。 |
| 批量入站 | 4 | 可对筛选结果解绑、清零、删除、导入和导出。流量由各台独立计量，切换节点后可管理其入站与用户。 |
| 回落 | 1 | 使用 sing-box 原生传输和路由，未嵌入 Xray。 |
| 接口说明 | 1 | 访问 `api/schema` 获取令牌接口 OpenAPI 描述。 |
| 主机与内核 | 8 | 主机监控提供网络接口、CPU、内存、连接、在线人数历史和磁盘信息。Fail2ban 只显示默认套接字状态。 |
| 出站观测 | 2 | 使用内核 URLTest 和策略组延迟，未保存单成员历史延迟。 |
| 版本与更新 | 3 | 核心管理和面板设置可检查 GitHub 正式版、确认更新及查询进度。 |
| 配置、迁移和证书 | 5 | 配置下载、整库迁移、自动生成用户 UUID 和面板证书信息。私钥文件由系统管理。 |
| 进程 | 1 | 面板监控受管内核，不提供通用进程树。 |
| 专用密钥 | 4 | 使用 sing-box REALITY X25519 自动生成，不嵌入 Xray 专用算法。 |
| 内核和面板维护 | 5 | 本机及节点支持内核启停、重启和面板重启。面板可在线升级，内核版本由安装脚本指定。 |
| 地理数据 | 2 | 路由规则页管理内联、文件、远程规则集，更新由内核完成。 |
| 日志 | 3 | 系统日志集中展示内核与面板消息，支持过滤、导出和清空。外部 VPN 日志不适用。 |
| 数据库导入 | 1 | `-restore` 恢复到空库，支持 SQLite 和 PostgreSQL 迁移。 |
| 证书 | 3 | 主机和节点可显示证书 SHA-256，未内置专用 ECH 生成器。 |
| REALITY 目标 | 2 | 可维护候选域名和复用已配置域名，手动选择 SNI。不提供网络扫描。 |
| 来源 IP | 1 | 用户管理中的活动与设备可查看来源地址。 |
| 用户 | 16 | 搜索用户名、备注、UUID、订阅令牌或 Telegram ID。支持建立、修改、删除、绑定、解绑、续期预览和附加分享链接。 |
| 专属 VPN 设备 | 3 | 按确认不引入外部设备管理。 |
| 用户批量操作 | 16 | 按状态、分组或入站筛选，全选结果后可批量创建、启停、删除、增减额度、延长有效期、导入导出及重置流量。 |
| 分组与用量 | 9 | 可管理分组、限定附加主机、筛选组员并校正或重置用量。 |
| 活动与设备 | 12 | 并发来源 IP、近期 IP 记录、订阅设备登记与封禁、在线状态、最后在线、每日用量。以 SingUI 用户 ID 关联。 |
| 分享链接 | 3 | 订阅管理提供二维码和标准分享链接。可按用户附加外部节点，自动转换到 sing-box 和 Clash/Mihomo，原始链接及 Base64 保留原文。未接入 Happ 加密短链。 |
| 远程节点 | 15 | HTTPS、分级令牌、CA 与客户端证书。支持分组筛选、连接测试、定时巡检、故障恢复通知、远程配置和跨节点创建用户。证书由管理员签发。 |
| 远程维护 | 3 | 支持批量启停或重启内核、重启面板、查看流量和主机历史。节点详情及远程工作区支持检查和更新 SingUI。 |
| 订阅主机 | 13 | 按入站与分组设置别名、地址、端口、SNI，支持排序、批量开关和清空。 |
| 握手域名 | 5 | 在面板设置维护列表，在入站选择目标，不进行自动探测或换站。 |
| 备份与 MCP | 2 | 可发送加密整库备份到配置的 Telegram 私聊。MCP 提供只读状态工具。 |
| 系统设置 | 7 | 可修改账户、恢复初始网络配置、重启面板。保存配置时交由选定内核校验。 |
| 消息 | 5 | 支持 Telegram、SMTP、Discord 和企业微信通知及测试。 |
| 配置与令牌 | 5 | 可查看当前配置、管理分级令牌和有效期，选择绑定客户端证书。 |
| 原生配置 | 5 | 可导入、导出配置，显示出站流量，内核校验并应用修改。 |
| 第三方 VPN | 3 | 按确认不接入供应商账号和自动注册服务。 |
| 出站和路由 | 6 | 流量重置、策略组测速与切换、基于输入条件模拟本地规则，模拟时标记未计算的规则。 |
| 规则集 | 4 | 使用原生规则集和标签，支持 JSON 编辑及内核校验，不解析 Xray GeoData。 |
| 出站订阅 | 6 | 支持公网 HTTPS sing-box JSON 订阅、手动刷新、移动、移除和直接导入出站。 |
| 订阅均衡 | 3 | 订阅全局可选 selector 或 urltest，暂不支持多组自定义嵌套。 |
| 订阅入口 | 4 | `sub/{token}` 支持自动识别、sing-box、Clash、原始链接和 Base64，另有设备登记状态。Clash 可选开源规则集、导入已有规则、调整匹配顺序和兜底策略。 |
| 实时指标 | 1 | `ws` 只对同源登录会话提供实时采样。 |

## 上游路径索引

以下路径省略公共前缀 `/panel/api/`。带前导斜杠的路径为上游独立入口。

- **登录与退出**　`/login`、`/logout`、`/csrf-token`
- **上游推广**　`/sponsors`
- **两步验证**　`/getTwoFactorEnable`
- **入站一览**　`inbounds/list`、`inbounds/trafficSnapshot`、`inbounds/list/slim`、`inbounds/options`
- **AmneziaWG**　`inbounds/amneziawgKernelReadiness`
- **节点分享**　`inbounds/allLinks`
- **入站编辑与排序**　`inbounds/get/{id}`、`inbounds/add`、`inbounds/del/{id}`、`inbounds/bulkDel`、`inbounds/update/{id}`、`inbounds/setEnable/{id}`、`inbounds/{id}/subSortIndex`、`inbounds/{id}/resetTraffic`
- **批量入站**　`inbounds/{id}/delAllClients`、`inbounds/resetAllTraffics`、`inbounds/import`、`inbounds/pushClientTraffics`
- **回落**　`inbounds/{id}/fallbacks`
- **接口说明**　`openapi.json`
- **主机与内核**　`server/status`、`server/fail2banStatus`、`server/networkInterfaces`、`server/cpuHistory/{bucket}`、`server/history/{metric}/{bucket}`、`server/overviewHistory/{bucket}`、`server/xrayMetricsState`、`server/xrayMetricsHistory/{metric}/{bucket}`
- **出站观测**　`server/xrayObservatory`、`server/xrayObservatoryHistory/{tag}/{bucket}`
- **版本与更新**　`server/getXrayVersion`、`server/getPanelUpdateInfo`、`server/getUpdateStatus`
- **配置、迁移和证书**　`server/getConfigJson`、`server/getDb`、`server/getMigration`、`server/getNewUUID`、`server/getWebCertFiles`
- **进程**　`server/descendants`
- **专用密钥**　`server/getNewX25519Cert`、`server/getNewmldsa65`、`server/getNewmlkem768`、`server/getNewVlessEnc`
- **内核和面板维护**　`server/stopXrayService`、`server/restartXrayService`、`server/installXray/{version}`、`server/updatePanel`、`server/setUpdateChannel`
- **地理数据**　`server/updateGeofile`、`server/updateGeofile/{fileName}`
- **日志**　`server/logs/{count}`、`server/xraylogs/{count}`、`server/amneziawglogs/{count}`
- **数据库导入**　`server/importDB`
- **证书**　`server/getNewEchCert`、`server/getCertHash`、`server/getRemoteCertHash`
- **REALITY 目标**　`server/scanRealityTarget`、`server/scanRealityTargets`
- **来源 IP**　`server/clientIps`
- **用户**　`clients/list`、`clients/attachCandidates`、`clients/list/paged`、`clients/get/{email}`、`clients/get`、`clients/get/subId/{subId}`、`clients/get/tgId/{tgId}`、`clients/add`、`clients/renewalPreview`、`clients/update/{email}`、`clients/update`、`clients/del/{email}`、`clients/del`、`clients/{email}/attach`、`clients/{email}/detach`、`clients/{email}/externalLinks`
- **专属 VPN 设备**　`clients/wireguardDevices`、`clients/wireguardDevices/limit`、`clients/wireguardDevices/{deviceId}`
- **用户批量操作**　`clients/resetAllTraffics`、`clients/delDepleted`、`clients/delOrphans`、`clients/export`、`clients/import`、`clients/bulkAdjust`、`clients/bulkEnable`、`clients/bulkDisable`、`clients/bulkDel`、`clients/bulkCreate`、`clients/groups/bulkAdd`、`clients/groups/bulkRemove`、`clients/bulkAttach`、`clients/bulkAttach/{id}`、`clients/bulkDetach`、`clients/bulkResetTraffic`
- **分组与用量**　`clients/groups`、`clients/groups/{name}/hosts`、`clients/groups/{name}/emails`、`clients/groups/create`、`clients/groups/rename`、`clients/groups/delete`、`clients/groups/resetTraffic`、`clients/resetTraffic/{email}`、`clients/updateTraffic/{email}`
- **活动与设备**　`clients/ips/{email}`、`clients/clearIps/{email}`、`clients/hwids/{email}`、`clients/hwids/{email}/{id}`、`clients/hwids/{email}/{id}/block`、`clients/onlines`、`clients/onlinesByGuid`、`clients/clientIpsByGuid`、`clients/activeInbounds`、`clients/lastOnline`、`clients/traffic/{email}`、`clients/usageHistory/{email}`
- **分享链接**　`clients/subLinks/{subId}`、`clients/happLink/{id}`、`clients/links/{email}`
- **远程节点**　`nodes/list`、`nodes/mtls/ca`、`nodes/mtls/trustCA`、`nodes/mtls/reloadClient`、`nodes/get/{id}`、`nodes/webCert/{id}`、`nodes/add`、`nodes/update/{id}`、`nodes/del/{id}`、`nodes/setEnable/{id}`、`nodes/test`、`nodes/certFingerprint`、`nodes/inbounds`、`nodes/probe/{id}`、`nodes/restartXray/{id}`
- **远程维护**　`nodes/restartPanel/{id}`、`nodes/updatePanel`、`nodes/history/{id}/{metric}/{bucket}`
- **订阅主机**　`hosts/list`、`hosts/raw`、`hosts/get/{groupId}`、`hosts/byInbound/{inboundId}`、`hosts/tags`、`hosts/add`、`hosts/update/{groupId}`、`hosts/del/{groupId}`、`hosts/setEnable/{groupId}`、`hosts/reorder`、`hosts/bulk/add`、`hosts/bulk/setEnable`、`hosts/bulk/del`
- **握手域名**　`realityWatch/list`、`realityWatch/status/{id}`、`realityWatch/save/{id}`、`realityWatch/switch/{id}`、`realityWatch/test`
- **备份与 MCP**　`backuptotgbot`、`mcp`
- **系统设置**　`setting/all`、`setting/defaultSettings`、`setting/factoryDefaults`、`setting/update`、`setting/validateRegex`、`setting/updateUser`、`setting/restartPanel`
- **消息**　`setting/testSmtp`、`setting/testTgBot`、`setting/tgBotCapabilities`、`setting/testDiscord`、`setting/testWechat`
- **配置与令牌**　`setting/getDefaultJsonConfig`、`setting/apiTokens`、`setting/apiTokens/create`、`setting/apiTokens/delete/{id}`、`setting/apiTokens/setEnabled/{id}`
- **原生配置**　`xray/`、`xray/getDefaultJsonConfig`、`xray/getOutboundsTraffic`、`xray/getXrayResult`、`xray/update`
- **第三方 VPN**　`xray/warp/{action}`、`xray/nord/{action}`、`xray/pia/{action}`
- **出站和路由**　`xray/resetOutboundsTraffic`、`xray/testOutbound`、`xray/testOutbounds`、`xray/balancerStatus`、`xray/balancerOverride`、`xray/routeTest`
- **规则集**　`xray/geodata/files`、`xray/geodata/categories`、`xray/geodata/entries`、`xray/geodata/validate`
- **出站订阅**　`xray/outbound-subs`、`xray/outbound-subs/{id}`、`xray/outbound-subs/{id}/del`、`xray/outbound-subs/{id}/refresh`、`xray/outbound-subs/{id}/move`、`xray/outbound-subs/parse`
- **订阅均衡**　`sub-balancers`、`sub-balancers/{id}`、`sub-balancers/{id}/del`
- **订阅入口**　`/{subPath}{subid}`、`/{subPath}{subid}/hwid-status`、`/{jsonPath}{subid}`、`/{clashPath}{subid}`
- **实时指标**　`/ws`
