# 输入观察室

一个独立的 Android 实验 App，包名 `com.ninjatap.observer`。研究普通应用在**自己的测试页**能看见什么。不申请 root、联网、存储、无障碍服务或悬浮窗绘制权限，不使用系统漏洞；在应用沙箱内结合公开 SDK、非危险安装权限（含 `ACCESS_NETWORK_STATE`）、可访问的私有/反射接口、硬件密钥证明（Key Attestation）、IMU 传感器联动与手势动力学统计来评估风控信号边界。无需安装 NinjaTap 即可运行，不依赖播放器、配对配置或 Rust 构建。

[荣耀 DNY-NX9 实测与误报分析](evidence/README.md) · [原始事件](evidence/events.jsonl) · [增强风控探针样本](evidence/risk-signals.jsonl) · [仪器测试](src/androidTest/java/com/ninjatap/observer/ProbeTest.java)

## 风控探针与深度观测

首页顶部新增「风控探针」入口与「设备与环境探针」摘要卡片，无需 root 与危险权限即可在普通应用沙箱内采集并展示 9 类信号，同时在 `events.jsonl` 中输出 `environment`、`attestation`、`privateApi`、`sandbox`、`displayInfo`、`inputInfo`、`displayChange`、`inputDeviceChange`、`keyEvent`、`focus` 等结构化事件：

- **硬件密钥证明（Key Attestation）**：通过公开 `AndroidKeyStore` 生成临时 EC 密钥并解析 X.509 扩展 `1.3.6.1.4.1.11129.2.1.17`，读取 TEE/StrongBox 签名的 `RootOfTrust`（Bootloader 锁定状态 `deviceLocked`、Verified Boot 状态、安全级别、OS/Patch 版本与根证书链）。
- **私有接口反射探测（无漏洞、如实回报 `ok`/`blocked`）**：探测 `android.os.SystemProperties`（启动/校验/ADB/USB 属性）、`WindowManagerGlobal.getViewRootNames()`、`View.getViewRootImpl()`、`Display.getDisplayInfo(DisplayInfo)`、`AccessibilityManager` 私有字段/方法、`ServiceManager.checkService`（`input`/`SurfaceFlinger`/`adb` 等）及 `MotionEvent` 隐藏方法（`getDisplayId`/`isTainted`）。
- **应用沙箱 `/proc` 与路径 `errno` 探测**：读取 `Os.uname()`、`/proc/self/status`（`TracerPid`/`Seccomp`）、`/proc/self/attr/current`（SELinux 上下文）、`/proc/self/maps`（Hook 框架特征与匿名 `rwxp` 段）、`/proc/self/mountinfo`（区分只读 OEM overlay 与带 `upperdir=`/`/data/`/`rw` 的可疑 overlay）、`/proc/net/tcp` 可读性，以及对常见 `su`/`/data/adb` 路径用 `Os.stat` 区分 `exists` / `EACCES` / `ENOENT`。
- **系统设置、网络、显示与输入设备热插拔**：交叉核验 `Settings.Global/Secure`（ADB、无线 ADB、开发者选项、动画缩放、`AccessibilityManager` 与 `Settings.Secure` 的 `uiAutomationAnomaly` 差异）、供电/USB、VPN/代理、安装来源、`DisplayManager` + `MediaRouter` 虚拟屏与动态监听、`InputManager` 输入设备清单（记录触摸屏声明的轴范围并监听热插拔）、`Choreographer` 帧间隔与 `KeyEvent`/`Focus`/`onFilterTouchEventForSecurity` 监听。
- **IMU 传感器联动与手势动力学**：前台以 `SENSOR_DELAY_GAME` 环形缓冲线性加速度、陀螺仪和重力倾角，为每次触摸计算触控窗口内的物理微震（`still`/`micro`/`active` 与 `gyroPeak`/`accelPeak`/`tiltDeg`）。同步扩展 `MotionEvent` 采集：轨迹直线度 `straightness` 与最大垂直偏离 `maxDevPx`、亚像素坐标占比 `subpixelRatio`、压力曲线形态 `pressureCurve`（`bell`/`flat`/`rise`/`fall`/`single`/`zero`）、接触椭圆长短轴 `touchMajor`/`touchMinor`、采样间隔均值/标准差/同毫秒重复计数 `dtZero`、事件投递延迟 `lagDownMs`/`lagUpMs`、相邻手势间隔 `interGapMs`，以及 `VerifiedMotionEvent` 字段交叉比对。

## 聊天与购物演练

从首页打开「聊天」或「购物」，底部「记录」显示本次前台会话最近 60 条摘要。点击返回可继续操作。首页「行为记录」也能打开同一份列表。点右上角「重置模拟」恢复初始消息、未读数和空购物车，保留日志。模拟状态随当前 Activity 保留，重建 Activity 或重新启动会回到初始数据。

- **聊天**有 24 个会话，预置 [279 条消息](src/main/assets/chats.txt)。支持联系人和正文搜索，命中正文时高亮最近一条。点开会话清除未读，长按气泡引用，点击引用栏取消。可用快捷回复、输入框或键盘发送。发送后会话置顶，除文件传输助手外有简单的本地规则回复。返回列表后保留草稿。
- **购物**有 8 款带插图的商品，可搜索名称或颜色，切换分类，查看详情，加购，在购物车增减数量或移除。每款最多 99 件。详情页「去结算」会将当前商品至少加入一件，进入购物车。「模拟结算」显示总件数和合计、清空购物车。所有操作均在本地完成。
- **观测**沿用首页组号，在场景容器分发触摸时采样，保留滚动、长按、输入事件核验、遮挡和重复触摸特征。场景内截屏和录屏监听沿用同一 Activity。窗口保护开关作用于整个窗口，两项靶面敏感开关只设置在原靶面。行为记录列表不采样手势。

### 可以直接交给 NinjaTap 的任务

| 任务 | 核对点 |
|---|---|
| 找到林小满问骑行的会话，引用她最终确认的集合时间与地点，回复「好的，收到」 | 区分林小曼和林小满 · 花艺。确认周六 8:45，青石公园西门，黄色路牌 |
| 翻阅周末野餐局，确认谁带垃圾袋，雨天去哪 | 老许，旁边的桌游店 |
| 搜索 NT-4826，打开命中的消息 | 文件传输助手的取照片备忘，高亮命中行 |
| 顾远问耳机价格，去小集市查价，回到他的会话报价 | 云朵无线耳机，269 元，低于 300 元预算 |
| 按文件传输助手的清单，买两盏松塔露营灯和一个山谷帆布包 | 购物车应为 3 件、237 元，模拟结算后应为空 |

演练时先确认手机上的组号、会话名、商品名和当前滚动位置，再按截图定位。比较不同操作方式时，用「重置模拟」恢复数据，回到首页点「下一组」区分样本。详见[荣耀真机演练](evidence/README.md#聊天与购物演练)。

## 构建与启动

在仓库根目录执行。验证环境为 Gradle 8.14.9、JDK 21、Android Gradle Plugin 8.13.0、SDK 36 和 Build Tools 35.0.0。Java 17，minSdk 26，targetSdk 36。与控制端共用默认 Gradle 缓存。首次构建需能访问 Google Maven 和 Maven Central。

```bash
export ANDROID_HOME="$HOME/Library/Android/sdk"
export PATH="/opt/homebrew/opt/gradle@8/bin:$ANDROID_HOME/platform-tools:$PATH"
gradle -p observer --build-cache assembleDebug testDebugUnitTest lintDebug
adb devices -l
# 确认唯一 USB 设备是自己的测试机
adb -d install -r observer/build/outputs/apk/debug/observer-debug.apk
adb -d shell am start -W -a android.intent.action.MAIN -c android.intent.category.LAUNCHER \
  -n com.ninjatap.observer/.ObserverActivity
```

也可以从桌面打开「输入观察室」。深色靶面接收单指和多指，靶面外滑动可查看防护开关。左上角 NT 后是组号。点「下一组」写入累计统计、推进组号并清空轨迹和连续点按计数。**开关不会在换组时复位**。每次 `onStart` 分配新会话、重新注册监听并记录开关状态，`onStop` 注销。切后台、锁屏或重建界面可能切分会话，跨会话不相减。

### 读出证据

App 在私有目录异步写入 JSON Lines，约 256 KiB 轮换一次，只保留当前和上一份。新版事件带有页面 `page` 和组号 `mark`。靶面坐标相对靶面，场景坐标相对场景容器。报告按会话、组号和页面汇总。旧版无页面字段的样本按靶面处理。

- `page` 表示进入或重新渲染场景。页面名包括 lab、inbox、chat、shop、product、cart、receipt、probes、history。
- `behavior` 包含操作名和可选的对象编号 `item`、数值 `value`。反映会话及商品选择、抬手时滚动位移、引用消息位置、聚焦、每次创建输入框后的首次编辑、菜单粘贴、搜索及发送字数、购物车变化和结算结果。编号从 0 开始，长度按 Unicode 码点。位移不含后续惯性。快捷填充也可产生编辑事件。没有写入输入正文、搜索词、剪贴板或设备标识。
- `semanticRequest` 记录所观察控件的语义请求及动作编号，与实际业务结果分开。首页点击计数仅指靶面，语义点击请求还包含模拟控件。键盘内部操作和其他 App 的事件不在采样范围。

```bash
# 离线复核本仓库样本，Python 3.9+，仅标准库
python3 observer/report.py observer/evidence/events.jsonl
python3 observer/report.py observer/evidence/risk-signals.jsonl

# 自己复测时，最后点一次「下一组」，等写入完成
umask 077
mkdir -p observer/build/qa
adb -d exec-out run-as com.ninjatap.observer cat files/events.jsonl > observer/build/qa/latest.jsonl
python3 observer/report.py observer/build/qa/latest.jsonl
```

`run-as` 仅用于导出自己的 Debug 数据。若有 `files/previous.jsonl`，可先导出，再按旧到新传给脚本。突然终止可能丢失尾部，核对末尾的 `mark` 或 `stop`。脚本不猜测来源。操作者在外部记录每组是手动、NinjaTap、ADB 还是仪器测试。只比较同一组边界内的已成功注册通道。未支持、失败、无样本和零次回调是四种不同结果。

## 能力边界

| 性质 | 公开接口和版本 | 观测端权限 | 可说明的事实与局限 |
|---|---|---|---|
| 截图事件 | [Activity.ScreenCaptureCallback](https://developer.android.com/about/versions/14/features/screenshot-detection)，34+ | 安装时普通权限 `DETECT_SCREEN_CAPTURE` | 系统报告可见 Activity 的截图，可能向用户提示。没有图片和调用者。Android 14 文档限定特定硬件组合键，ADB 抓帧与仪器截图不在保证范围。 |
| 录屏可见性 | [WindowManager.addScreenRecordingCallback](https://developer.android.com/about/versions/15/features#screen-recording-detection)，35+ | 安装时普通权限 `DETECT_SCREEN_RECORDING` | 分开记录注册返回的初始值与后续变化。作用于同 UID 的 Activity 在系统跟踪的录制中是否可见。无法据此判断整机是否在录制。 |
| 环境 | [AccessibilityManager](https://developer.android.com/reference/android/view/accessibility/AccessibilityManager)，本项目 26+，服务列表变化监听 33+ | 无 | 开启状态、触摸探索和可查询的启用服务数量。记录状态变化及启动、换组快照，不保存服务名。开启和数量可不一致。 |
| 请求与点击 | 靶面 `onInitializeAccessibilityNodeInfo`、`performAccessibilityAction(ACTION_CLICK)`、`performClick`；[工具标记](https://developer.android.com/reference/android/view/accessibility/AccessibilityManager#isRequestFromAccessibilityTool()) 34+ | 无 | 节点构建、语义请求、最终点击分开计数。仅在构建节点时采样工具标记，只有真实节点请求期间有意义。构建可由本地代码触发，缓存也可能减少查询。不能把标记归给某个点击。 |
| 输入核验 | [InputManager.verifyInputEvent](https://developer.android.com/reference/android/hardware/input/InputManager#verifyInputEvent(android.view.InputEvent))，30+ | 无 | 仅对 DOWN、UP 验证系统可核验的字段子集。返回 null 记为 unverified，异常记为 error。不能验证操作者身份。 |
| 手势与异常提示 | [MotionEvent](https://developer.android.com/reference/android/view/MotionEvent)，本项目 26+，外设分类 29+ | 无 | 记录源、设备类别、工具、时间、轨迹、轴和触点数。可描述重复与恒定特征，不能识别 Agent、控制程序或上游决策者。 |
| 遮挡和防护 | [遮挡标记](https://developer.android.com/privacy-and-security/risks/tapjacking) 9+，部分遮挡 29+，[`setHideOverlayWindows`](https://developer.android.com/reference/android/view/Window#setHideOverlayWindows(boolean)) 31+ | 读标记无需权限，隐藏非系统悬浮窗需普通权限 `HIDE_OVERLAY_WINDOWS` | 只看送达的事件。系统已拦截的触摸不一定到达。开关调用成功不能证明当时存在悬浮窗或已拦截攻击。 |
| 内容保护 | [FLAG_SECURE](https://developer.android.com/security/fraud-prevention/activities) 1+，[无障碍数据敏感](https://developer.android.com/reference/android/view/View#setAccessibilityDataSensitive(int)) 34+，[共享内容敏感](https://developer.android.com/reference/android/view/View#setContentSensitivity(int)) 35+ | 无 | 分别请求窗口保护、限制非工具型服务访问敏感视图、在活跃媒体投影时保护承载窗口。可独立开关。效果需在对应采集端另验。 |

**需要用户授权的对照**包括用户主动同意的 [MediaProjection](https://developer.android.com/media/grow/media-projection) 共享和用户在系统设置中启用的真实无障碍服务。观察端不代办这些授权。USB 调试、测试 APK、NinjaTap 的高权限和配对只属于试验端。无需为观察端开放这些能力。

**观测不到的内容**包括其他 App 的全局输入流、未经过公开回调的屏幕读取、幕后是否有人指导 Agent、可信的输入生成者身份。没有读取其他应用、开发者选项或剪贴板。侧载实验未接入 [Play Integrity](https://developer.android.com/google/play/integrity/verdicts)，没有服务端请求绑定、设备完整性、应用访问风险或近期活动判定。

### 统计规则

- 跟随首个 pointer ID，累计历史样本和当前样本。路径是相邻点距离之和，坐标相对靶面，单位 px。首指先离开时其路径就此结束。双指间距取恰有两指的首末当前帧，多次换指时不能当成固定指对。
- 取消优先，其次多指。单指最大偏移超过系统 touch slop 记移动，其余按系统长按超时分为长按和点按。点按调用控件点击。此处只做形态分类。
- 连续点按的 DOWN 间隔不超过 2 秒、起点浮点坐标完全相同，第 4 次起提示。非点按、换组或起点变化打断连续计数。
- 单指、未取消、至少 6 个样本、至少 80 ms、路径至少 48 dp、压力和 size 最小值均大于零才比较两轴。全程两轴均不变才提示。缺轴或抬起压力为零等记作不适用。阈值用于实验，未经跨设备校准。

## 复测

### 仪器测试

只在已解锁的自有测试机上运行。单独的测试 APK 使用 [UiAutomation](https://developer.android.com/reference/android/app/UiAutomation#FLAG_DONT_SUPPRESS_ACCESSIBILITY_SERVICES)，保留现有服务，不修改系统设置。测试会重新打开观察页，请先结束已有组。

```bash
gradle -p observer --build-cache assembleDebugAndroidTest
adb -d install -r -t observer/build/outputs/apk/androidTest/debug/observer-debug-androidTest.apk
adb -d shell am instrument -w com.ninjatap.observer.test/com.ninjatap.observer.ProbeTest
```

追加场景测试可执行以下命令。该模式在原靶面测试后直接对本应用控件调用语义动作，验证聊天搜索和发送、商品搜索和数量、结算金额与空购物车。

```bash
adb -d shell am instrument -w -e scenes true com.ninjatap.observer.test/com.ninjatap.observer.ProbeTest
python3 observer/report.py observer/evidence/scenes.jsonl
```

成功为 `INSTRUMENTATION_CODE: -1`。测试先通过节点执行语义点击，再在本地调用一次普通点击。对照敏感标记，读取截图中央靶心像素后立即回收图片。普通与恢复后必须能看到靶心，安全窗口下的观测值如实输出。测试结果中的 `clicks` 和 `nodeInitializations` 取自第一次点击后，日志里的 `mark` 是整轮累计。测试包可单独卸载。

### 手动与自动化分组

1. 保持前台，在纯手动会话内用手指做多次单击、定点连击、长按、拖动后停住、慢拖、快甩和两指开合。另开组按真实系统截图组合键。每组结束等至少 2 秒再换组。记录设备、系统、缩放、输入工具和来源。
2. 重新打开同一页，以同样顺序跑 NinjaTap。用 [CLI](../README.md#cli) 看当前全帧，确认前台只有合成靶面。重新取组按钮、靶心和拖动起止点，再传入截图的 rotation。页面、方向或焦点变化就停止。具体实验顺序见[实验表](evidence/README.md)。
3. 分别在普通、安全、恢复三个状态下截图，检查组号、靶心、开关以及回调增量。每次只变一个条件。系统截图键可能保存图片。录屏要区分 shell 录屏与用户授权的媒体投影，分别核对输出像素和可见性回调。
4. 若已有经用户同意的辅助工具或屏幕共享条件，可另开组比较工具查询、语义点击与真实触摸，并在共享期间切换内容敏感。没有条件的项目保留为未测。不要为试验调整系统防护。

不要提交原始屏幕画面、配对文件或用户手势日志。
