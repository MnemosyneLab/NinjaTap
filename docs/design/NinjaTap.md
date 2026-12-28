# NinjaTap

只针对一台 HONOR DNY-NX9（Android 16，KernelSU）。电脑上的 Agent 通过本机 CLI 或 MCP 服务操作手机。手机上的 App 在拿到 root 之后，点一次开启，在后台提供截图和触控的 HTTPS 服务。

测量数值见 [DNY-NX9 实测](../devices/DNY-NX9.md)。触控轴、帧格式和真实手势的形状以那份记录为准。

## 1. 手机

App 包名 `com.ninjatap.player`。界面上设置端口、令牌和绑定地址。绑定地址列出 `0.0.0.0` 和当前的 IPv4，默认选无线网。选 `0.0.0.0` 时，状态行显示无线网地址，电脑用那个地址连接。播放器首次启动时生成自签名证书。私钥和证书保存在 App 的私有目录，界面显示证书的 SHA-256 指纹。

点开启后，App 调用 `/system/bin/su`，把 `phone/` 里的 aarch64 播放程序放到 `/data/local/tmp/ninjatap` 并执行。播放进程的域是 `u:r:ksu:s0`。通知栏留着监听地址。点停止就结束这个进程。

这个 App 要在 KernelSU（或同类的 root 管理器）里允许 root。允许之前，应用进程里看不到 `/system/bin/su`。允许之后如果应用还开着，划掉再打开。测量页 `com.ninjatap.touchtest` 不授予 root。

没有开机自启。重启之后，root 还在的话，打开 App 再点一次开启。

播放进程只做这些事：

- `GET /screencap`：通过常驻子进程（`ninjatap --capture-worker`，降权至 `uid=1003` / `AID_GRAPHICS`）直连 `SurfaceFlingerAIDL` 的 `captureDisplayById`（开启 `captureSecureLayers = true`、关闭 `allowProtected = false`），直接从 `AHardwareBuffer` 编码当前屏幕方向的 RGB24 PNG，并在 `X-NinjaTap-Rotation` 响应头中标记方向；原生通道异常时自动重拉一次，仍不可用时回退到 `/system/bin/screencap -p -d <display-id>`。该路径不创建 `VirtualDisplay` / `MediaProjection`、不落盘、不修改目标应用窗口的 `FLAG_SECURE`，也不会触发 Android 14+ 的截屏/录屏回调。
- `GET /screen`：读取主屏的方向和当前帧尺寸
- `POST /inject`：接收当前画面的像素坐标及方向，将坐标转回触摸屏原生方向后按序列写入 `/dev/input/event6`
- 请求头 `Authorization: Bearer <令牌>`
- 灭屏时拒绝截图和触控。当前方向与触控请求中的方向不符时拒绝写入。
- 进程退出时如果还有触点，先写抬起

坐标以当前全帧的左上角为原点。手机把转回原生方向后的像素乘 8，把电脑给的压力、长短轴和触点方向原样写入。

手机在写入触控前检查整条轨迹的坐标，轨迹中的等待时间合计最多 15 秒。服务支持并发接收连接和读取请求。请求体最多 256 KiB，读取时限为 5 秒。截图、触控和剪贴板可以并行，每类同时最多执行一个请求。同类请求重叠时返回 `device busy`（HTTP 503）。主机可在手势命令返回后用现有截图接口观察结果。

失败时 `status` 为 `screen_off`、`rotation`、`rotation_changed`、`no_device`、`closed`、`unauthorized`、`contact`。

### 屏幕控制与唤醒

`POST /screen/lock` 和 `POST /screen/unlock` 仍要求配对认证与空请求体。处理期间播放器同时占用触控和截图通道。解锁先完成亮屏请求，再建立本地连接，避免占用 Java 发出就绪字节后等待命令的 1 秒窗口。锁屏不发亮屏请求。

1. Rust 通过非阻塞 Unix Socket 连接当前服务，最多等 600 毫秒收取 `R`。正常时直接通过同一条连接发送一次控制命令。
2. 连接失败、就绪超时或提前断开时，丢弃未发送命令的连接，向未导出的 `WakeReceiver` 发送一次显式广播。广播只通知本应用，最多等 2 秒。收到错误的就绪字节时立即拒绝执行。
3. 广播结果仅作诊断。使用新连接再次等待 `R`，最多 2 秒。即使广播收到了回执，也必须由控制线程重新确认就绪。接收器不打开界面、不启动服务、不接收控制指令。若服务已经退出，需从 App 重新开启。
4. 一旦开始写命令，任何报错均不会触发重发。最多等 16 秒读取以换行结尾的短响应，无需等待断开。Rust 控制流程的总预算为解锁 23 秒、锁屏 18 秒。若等待结果超时，Java 可能仍在工作。播放器检测到 HTTP 请求已取消时，会在发送前放弃尚未提交的动作。

| 状态 | 含义与处理 |
| --- | --- |
| `screen_wake_failed` | 亮屏请求失败，尚未发送控制命令 |
| `screen_bridge_unavailable`、`screen_bridge_connect_timeout` | 无法连接本地监听器，检查 App 服务是否正常 |
| `screen_bridge_ready_timeout`、`screen_bridge_ready_disconnected`、`screen_bridge_invalid_ready` | 未收到有效的就绪信号，未发送控制命令 |
| `screen_bridge_write_timeout`、`screen_bridge_disconnected` | 发送或等待期间通信失败，核对状态再操作 |
| `screen_bridge_result_timeout`、`screen_bridge_invalid_reply` | 命令已发送，结果未知，不自动重试 |

查看 Android 日志的 `NinjaTap` 标签。Rust 通过容量为 32 的队列异步输出 `NINJATAP_BRIDGE` 阶段名和耗时，队列满时丢弃日志。Java 记录接收广播、发送就绪、收到指令、回包和异常阶段。仅记录阶段与时长，不记录 PIN、命令字节、配对信息、套接字名或回包原文。`wake_ack` 表示收到接收器回执，`wake_unconfirmed` 表示回执未识别，`wake_command_failed` 表示广播命令失败。若有回执却仍然发生就绪超时，需进一步检查监听线程。`GET /screen` 只报告显示状态，无法证明 Java 正在响应或手机已解锁。

## 2. 电脑

Go 入口在 `host/cmd/ninjatap`。CLI 和 `ninjatap mcp` 共用 `internal/session`。其中 `internal/phone` 负责 HTTPS 和文件传输，`internal/gesture` 生成手势，`internal/vision` 提供可选的本机识别。`internal/mcpserver` 通过 Go MCP SDK 提供 stdio 服务，标准输出只放 MCP 消息。命令行和 MCP 资源 `ninjatap://guide` 读取同一份内嵌指南。

配置项是 `NINJATAP_URL`、`NINJATAP_SECRET` 和 `NINJATAP_TLS_FINGERPRINT`。客户端在发送 Bearer 令牌前校验证书指纹，拒绝重定向。安装和配对见 [README](../../README.md)。

MCP 会话沿用最新成功截图的方向。同一会话的截图、手势、导航和锁屏控制互斥。会话从点击前验证到动作后观察结束都持有同一把锁，避免后续输入改变正在观察的画面。CLI 每次启动是独立会话。手势默认先读取当前方向，也可显式传入 `--rotation` 指定截图时的方向。播放器会在注入前再次比对。CLI 的 `--view` 仅将等比缩小的完整预览坐标换回原图像素，之后与 MCP 使用相同的轨迹校验。

### 主机端的画面比较

- 观察动作时，先记录基准帧，执行一次输入，再按 32×32 像素的小块比较所选区域。比较基准帧判断是否有变化，比较相邻帧判断变化是否已持续停止至少 160 毫秒。可在同一帧检查 OCR 子串。超时不重放输入。
- 点击前同时核对页面、目标区域和落点附近的细节。要求验证文字时，OCR 后重新截图复核。显著变化、缺少可识别细节或文字不唯一都会阻止输入。MCP 会话最多缓存一张未裁剪截图的原图，用随机标识引用，后续成功截图或执行动作时失效。不同进程和手机端的用户操作不受会话锁约束，视觉校验与点击之间仍可能发生变化。
- 对纵向滚动，在相邻两帧内排除静止边栏，按行采样，寻找多个位置共同支持的位移，再用重叠区域检查对齐程度。证据不足时保留原区域。成功时仅去除文字和预期位置都匹配的 OCR 结果，新增图片保留最多 64 像素接缝。

### 工具

| 工具 | 作用 |
| --- | --- |
| `status` | 通过配对连接读取方向和尺寸。灭屏时报告 `screen_off`，不会唤醒设备 |
| `screenshot` | 默认返回全帧 PNG，支持内存、裁剪、缩略图或按绝对路径保存。OCR 返回文本、中心点、完整框和置信度 |
| `tap`、`tap_exact` | 普通点击每个轴最多偏移 4 像素，精确点击固定在指定像素 |
| `back`、`home` | 返回和回到桌面 |
| `lock`、`unlock` | 锁屏或请求手机使用本机保存的 PIN 解锁 |
| `pull`、`push` | 与共享存储流式互传文件，保护已有目标 |
| `taps` | 按顺序点多个像素，一次注入。每下重抽，中间空大约几十毫秒 |
| `long_press` | 按住大约给定的毫秒数 |
| `hold_drag` | 在起点停大约 `ms` 毫秒，不传则大约 500，不抬手，再拖到终点 |
| `drag` | 从一点拖到另一点，在终点停住再抬手 |
| `slow_drag` | 慢慢拖到终点，抬手时还在慢慢移动 |
| `flick` | 快速甩到终点，抬手时速度仍然很高 |
| `pinch` | 围绕一个中心，从起始间距变到结束间距 |
| `read_clipboard` | 读取剪贴板里的纯文本 |
| `write_clipboard` | 把一段文字写入剪贴板，不粘贴到输入框 |

Agent 默认直接看图。显式开启文字识别后，Mac 通过 cgo 调用 Vision 在内存里读原图。在这台机器上怎么点、怎么翻页，见 [操作这台手机](../operating.md)。

轨迹在调用这些工具时生成。点击大约 60ms，落点可以偏几个像素。`taps` 把多下这样的点击放进同一次注入，两下之间再空 40 到 110 毫秒，每下的接触分开重抽。一次最多 32 个点。长按时长偏开大约 8%，点会漂几个像素。按住再拖先在起点停大约 `ms` 毫秒，不传则大约 500，时长偏开大约 8%。手指不抬，再沿一条小弧拖到终点，停一下再抬。起点离左右边缘不到 140 像素就不会播放。拖动是一条小弧，先慢后快，再在终点停大约半秒。慢拖也是一条小弧，全程都在移动，抬手时大约 115px/s。快甩大约 250ms，速度逐渐加上去，最后一帧仍在快速移动时抬手。缩放不接收角度，角度、中心漂移和速度每次重抽，起止间距是给定的两个数。同一次操作每次的序列不同。

剪贴板由播放进程以 shell（uid 2000）调用 App 里的 `ClipboardCli`。Android 10 之后，后台应用可以写入剪贴板，读取只留给 shell、默认输入法或当前前台应用。读失败时状态是 `unavailable`，不是空字符串。

工具返回错误时，Agent 停下，不继续编下一个坐标。
