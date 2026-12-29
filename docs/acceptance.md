# 验收记录

日期：2026-12-29。源码 v0.1.0；模拟、真实媒体和平台分别记录。

| 层次 | 结果与范围 |
| --- | --- |
| 单元/模拟 | go test -race ./...、go vet ./... 通过；新旧 API、Basic/Bearer、分页、401/403/404/500、跳转拦截、URL 路径、绑定启动恢复/更新/凭据轮换/解绑、坏响应保留绑定和 SDK 路由；本机隔离 Mosquitto 实测 MQTT QoS1 遥测/离线状态、同源合并和解绑期间无迟到上报 |
| 真实上游 | 官方 MediaMTX 1.23.0 macOS arm64 二进制，Control API v3 真实认证和路径发现通过；非现场摄像头 |
| 真实 HLS | FFmpeg 仅生成无声测试图，320×180 10fps H264 baseline；经隔离 HTTP 子路径代理解码 10 帧通过 |
| 真实 WebRTC | Chrome headless 经 /rtc/ 子路径与 WHEP 播放，实际尺寸 320×180，捕获 12 个解码帧；API 读者数 2 |
| 断流恢复 | 停止合成发布后 online=false；重启发布后 online=true，原浏览器自动重新建立播放，媒体时间继续增长 |
| 容器运行 | 本机 Docker 服务在准备期间断开；改由 [GitHub Actions 52414592789](https://github.com/ThingsPanel/thingspanel-device-connector-mediamtx/actions/runs/52414592789) 验证 amd64 原生与 arm64 QEMU：非 root、只读根、drop-all capabilities、0.5CPU/128MiB 下健康和表单通过。固定摘要及架构镜像 ID 见 release/0.1.0/image-verification.json |
| 平台安装/遥测读回 | 未完成：准备期间本机容器服务断开。收尾时服务恢复，普通账号访问安装目录返回403，保存的管理员凭据不适用当前实例；受信目录纳入也未获验证。未更改共享签名目录或借用其他插件身份 |
| 现场摄像头 | 未测试；不能用合成媒体测试推断所有摄像头编码和公网网络兼容性 |

复现：安装 FFmpeg、Python Playwright 与本机 Chrome，准备官方 MediaMTX 二进制后运行：

```sh
MEDIAMTX_BINARY=/path/to/mediamtx python3 scripts/live_media.py /path/to/evidence
```

脚本只监听 127.0.0.1 的 59454、59480、59488、59489、59497 和 UDP 59419，使用临时随机 API 凭据，无音轨、不录制，结束清理自己启动的服务及发布进程。请确保端口空闲。生成 live-media.json、实际解码日志及合成画面截图。

测试代理只用于隔离验收，不随插件运行。真实部署 TLS、跨域、鉴权、ICE/TURN 需要按站点检查。
