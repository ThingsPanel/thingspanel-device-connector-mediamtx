# ThingsPanel MediaMTX 视频服务接入

面向已部署 MediaMTX 的视频运维人员：发现视频路径，将源就绪状态、读者数量和浏览器播放入口接入 ThingsPanel。插件 ID `mediamtx`，类别 device / 安防消防，原创代码 MIT。

只读取现有服务的 Control API，不提供转流、转码、录像和存储。观看时浏览器直接访问现有 MediaMTX。

签名 Agent 安装请使用 0.1.1 或更新版本。0.1.0 镜像带有安装器不接受的配置标签，不适用于该安装链路。

## 准备与兼容

需要 MediaMTX Control API v3 的 `GET /v3/paths/list`。支持旧版 ready/readers 和新版 online/readerCount。实测版本及边界见 [验收记录](docs/acceptance.md)。发现对象是已实例化路径，不把尚未使用的通配符规则当成具体摄像头。

ThingsPanel 需支持 SDK v1.1.0 托管身份、服务接入、设备绑定及 MQTT 遥测。安装器维护方还需把插件纳入该环境的受信签名目录。资源中心资料审核和安装目录是独立步骤。

## 使用

1. 管理员按 [安装说明](docs/install.md) 安装插件。
2. 租户创建接入点，base_url 填管理 API 根地址，如 `http://mediamtx:9997`。支持反向代理子路径。Basic 认证填 username/password，Bearer 填 api_key，二选一。只在可信网络且服务允许匿名访问时留空。
3. 按需填 hls_base_url 和 webrtc_base_url，如 `https://video.example.com/hls`、`https://video.example.com/rtc`。它们是浏览器地址，与管理地址可不同。URL 禁止嵌入凭据、查询令牌及片段。播放认证由现有服务或代理处理。
4. 发现并绑定路径，查看遥测和入口。路径区分大小写；发现编号包含服务地址哈希，切换服务地址后需核对绑定。启动、平台通知和周期对账都会恢复配置，解绑后清理 MQTT 连接。
5. 对路径 zone/cam，HLS 播放列表是 `/zone/cam/index.m3u8`，WebRTC 页面是 `/zone/cam/`，WHEP 是 `/zone/cam/whep`。插件不会为了轮询状态启动播放；读者打开入口时才建立会话。

| 遥测字段 | 含义 |
| --- | --- |
| api_reachable | 本次管理 API 成功为 1，失败为 0 |
| path_present | 路径存在为 1，仅 API 成功时提供 |
| ready | 真实输入源就绪为 1，否则 0；新版优先 online，不把占位画面当真实输入 |
| reader_count | readerCount 或旧版 readers 数组长度 |
| available | 新版可用状态，若提供；可包括占位内容 |
| poll_state | ready、not_ready、path_missing、api_error |
| observed_at | 插件本次观察的 UTC 时间，不是拍摄时间 |
| hls_url / hls_playlist_url | HLS 页面与播放列表，配置后提供 |
| webrtc_url / whep_url | WebRTC 页面与 WHEP 入口，配置后提供 |

每 10 秒轮询，同一上游配置在一轮内合并读取。API 失败会标离线并发送 api_error，但不编造源状态/读者数。平台可能保留旧 ready 值，需结合观察时间和 poll_state 判断。API 恢复后自动重试。绑定对账默认 60 秒，SERVICE_SYNC_INTERVAL 最低 5 秒。

播放网络、代理和 ICE 配置见 [网络说明](docs/network.md)。平台是否把入口字符串渲染成播放器取决于页面/看板组件，本插件不增加平台前端播放器。

## 开发

```sh
go test -race ./...
CONNECTOR_SERVICE_IDENTIFIER=mediamtx CONNECTOR_INSTANCE_ID=local CONNECTOR_LISTEN_ADDR=127.0.0.1:9001 go run .
curl http://127.0.0.1:9001/health
```

没有后端仍可验证健康、表单及发现。平台遥测需要真实托管身份和设备 MQTT 凭据。插件回调端口只向平台管理网络开放。第三方许可见 [声明](THIRD_PARTY_NOTICES.md)。

## 常见问题

- 发现为空：检查路径已实例化、API v3 和认证，通配符规则不是具体路径。
- API 正常但视频打不开：检查浏览器播放地址、证书、代理前缀及播放授权；API 可达并不代表媒体端口可达。
- WebRTC 页面打开无画面：检查 ICE 地址、端口/TURN 和浏览器编码能力；插件不转码。
- 需要凭据播放：通过现有服务/代理登录或授权，不把管理凭据放进遥测链接。
