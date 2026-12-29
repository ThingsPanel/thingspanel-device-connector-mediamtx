# Third-party notices

Original connector source is MIT. Dependency code retains its own license.

- ThingsPanel device-connector-sdk-go v1.1.0 (fa39f24ea7bdcbe781029ec515713e7804250134): Apache-2.0. Official LICENSE_SCOPE.md expressly covers this old archive, which lacked a license file. The official grant and Apache text are preserved under licenses/sdk/.
- Eclipse Paho MQTT Go v1.5.0: EPL-2.0 and EDL-1.0 (BSD-style alternative); original texts in licenses/paho/. Unmodified sources: https://github.com/eclipse-paho/paho.mqtt.golang/tree/v1.5.0 .
- gorilla/websocket v1.5.3: BSD-2-Clause; licenses/websocket/.
- golang.org/x/net v0.27.0 and x/sync v0.7.0: BSD-3-Clause; licenses/x-net/ and licenses/x-sync/.
- Go runtime and standard library: BSD-3-Clause; licenses/go/.

All license texts in licenses/ are included in container distributions. MediaMTX is an external service, not part of the connector image. This project packages no MediaMTX, FFmpeg or other media implementation. Comparison projects are not source dependencies. See docs/license-evidence.md.
