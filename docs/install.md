# 安装

发布 ID、connectorKey、运行服务标识统一为 mediamtx。安装条目 kind=service，入口 /app，HTTP 9001，健康 /health。示例目录的零 image_id 是占位，维护方需替换为目标架构真实本机镜像 ID。

1. 取得固定摘要镜像，按目标架构拉取或导入。
2. 安装目录维护方把示例条目加入目标环境的受信签名分发流程，核对 service_identifier、ACL 及 plugin/mediamtx/ 前缀，不覆盖其他条目。
3. 超级管理员从应用管理→插件管理安装，核对健康和版本。平台注入 CONNECTOR_INSTANCE_ID、CONNECTOR_SERVICE_IDENTIFIER、THINGSPANEL_BACKEND_URL、TP_PLUGIN_RUNTIME_TOKEN（或只读 token 文件）、TP_MQTT_BROKER；这些管理身份不由租户填写。
4. 租户按 README 创建自己的接入点、发现、绑定并读回遥测。

运行限制：UID/GID 10001:10001、只读根文件系统、drop-all capabilities、no-new-privileges；建议 0.5 CPU / 128 MiB。无需 Docker socket、视频目录或宿主机媒体端口。插件回调 HTTP 只向平台管理网络开放。

资源中心待审不表示可安装。本项目不会自行修改生产或共享签名目录。
