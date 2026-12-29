# 验收记录

2026-12-29。本记录区分镜像准备、真实软件媒体链路和平台功能；不把独立测试签名当正式分发签名。

| 验收层次 | 结果与边界 |
| --- | --- |
| 单元/模拟 | go test -race、go vet 通过；新旧 API、分页、认证、错误/跳转、URL、绑定新增/更新/凭据轮换/解绑及 SDK 路由。隔离 Mosquitto 实测 QoS1、同源合并和解绑后无迟到上报通过 |
| 真实媒体软件 | 官方 MediaMTX 1.23.0，320×180/10fps 无声合成 H264；HLS 经子路径代理解码10帧、Chrome WebRTC 解码12帧、readerCount=2、断流重连和浏览器续播通过。不是物理摄像头验收 |
| 0.1.0 实际安装 | **不通过**。真实本地 Agent prepare 返回400；精确镜像配置含3个 OCI 标签，安装器拒绝任何 Config.Labels。此前容器健康检查不能替代这项安装验证 |
| 0.1.1 双架构制品 | 修复仅涉及打包：来源/许可/提交改为 OCI 索引 annotations，运行镜像 Config.Labels 为空。GitHub Actions [52417821997](https://github.com/ThingsPanel/thingspanel-device-connector-mediamtx/actions/runs/52417821997) 的 amd64 原生/arm64 QEMU 健康、表单和安装器元数据门槛通过；匿名镜像与CI摘要一致 |
| 0.1.1 独立签名安装 | **通过**。独立本地 P-256 测试密钥和只含 mediamtx 的目录v2；官方现有Agent实际验签、prepare、grant、activate、status均通过。精确 arm64 image ID已核对，实际 UID65534:65534、只读根、64MiB/0.1CPU、cap-drop ALL、no-new-privileges。未修改共享签名目录 |
| 真实平台核心接入 | **通过**。现有 ThingsPanel CE1.4.10 健康环境、专属测试租户；使用公开API登记本插件服务并签发租户受限运行身份。表单、发现2个路径、绑定合成源、真实MQTT遥测和HLS入口读回通过。此路径使用独立Agent安装与公开服务注册，不等同平台应用管理页的一键安装 |
| 租户隔离 | **通过**。受限运行身份只读到本租户接入点；另一已有测试租户用同一接入点凭据发现设备被平台拒绝 |
| 平台断流和恢复 | 源断流后 ready=0/not_ready 已读回；独立恢复探针记录源 online=true 后平台自动回到 ready=1。存在观察到读回的明显延迟；完整串联验证的45秒预算曾超时，不能据此承诺10秒端到端刷新 |
| 尚未完成 | 接入点配置变更、容器重启恢复、管理API断开恢复、平台解绑的完整串联复测。准备更严格的新观察时间验证时，本机平台API先拒绝连接后持续超时，容器内部复核操作也超时。最后一轮先按校验归档恢复已消失的本机镜像缓存，prepare通过，但Docker启动结果未确认，Agent activate保护性返回409（要求owner review）；未绕过保护，未重启共享服务 |
| 正式安装入口 | 共享目录95条中未含mediamtx，本次未改该目录，应用管理页一键安装未验。独立签名材料只供本地验收，不能用作正式分发凭据 |
| 正式投稿 | 旧0.1.0投稿8951b982-c680-4c16-a080-f07e826541c9已读回rejected；按新的明确授权沿原账号提交0.1.1，新回执7e8b4370-7df9-489f-a689-1d9f4ec00f4d为pending。镜像与原0.1.1摘要相同，未覆盖旧制品，未调用审批 |

收尾：原生媒体源和合成发布进程已停止。自建Agent、辅助容器和精确准备容器均已确认移除；专属平台数据清理仍受本机API不可用阻断，需环境恢复后执行隔离清理脚本；插件激活租约15分钟、租户运行身份1小时。未重启共享服务。

证据见 `evidence/platform-0129/`，新版本摘要、架构镜像ID和候选目录见 `release/0.1.1/`。原0.1.0回执保留；0.1.1新回执见 release/0.1.1/market-receipt.json，pending不代表已上架。

## 媒体复现

安装 FFmpeg、Python Playwright 与本机 Chrome，准备官方 MediaMTX 二进制：

```sh
MEDIAMTX_BINARY=/path/to/mediamtx python3 scripts/live_media.py /path/to/evidence
```

脚本只使用隔离回环端口和临时随机 API 凭据，不录制媒体，结束清理自己的进程。
