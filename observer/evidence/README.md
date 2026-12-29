# 荣耀 DNY-NX9 对照实验

2026-12-29，Android 16 / API 36，竖屏 1264 × 2736，密度 3.5。观察端是单独安装的 Debug APK，三个普通权限均已授予。对照端是已配对的 NinjaTap 手机端 0.1 与 CLI 1.0.0，仓库基线 `b0ac2fb`。未重装控制端，未核定已装播放器对应的源码提交。手机本身有 KernelSU，观察端没有 root。没有更改安全设置。

**结论**　这台手机上可以观察到系统报告的截图和控件收到的语义点击。仅靠这些信号，无法可靠确认截图、触控是否来自 NinjaTap 或某个 Agent。所有来源标签均来自实验操作记录。

## 证据和口径

- [应用事件](events.jsonl)是最终 APK 三个会话的原始行，`ms` 是各会话的相对时间。运行 `python3 observer/report.py observer/evidence/events.jsonl` 可按组复核。组 0 从启动开始，`mark=N` 表示刚进入第 N 组，计数为累计值。
- [仪器结果](probe.txt)记录系统测试端的判断。[主机结果](host.txt)记录 APK 与 PNG 摘要、靶心 RGB、录屏解码结果。全帧仅用于本地核对，不入库。摘要用于匹配同一文件，不能单独证明截图内容。重复画面可能同哈希。
- 截图与录屏监听均注册成功，录屏初始值均为 `notVisible`。以下 0 次仅指观察窗口内没有对应回调。没有使用不可用通道补零。

## 屏幕

| 对照 | 采集端或系统结果 | 观察端 |
|---|---|---|
| 系统截图键，普通页 | ADB 发送一次 [KEYCODE_SCREENSHOT](https://developer.android.com/reference/android/view/KeyEvent#KEYCODE_SCREENSHOT)，系统处理按键 | `80cdbddc` 第 1 组，8813 ms 收到 1 次截屏回调，早于事后核对画面 |
| 系统截图键，安全窗口 | 同一键一次，系统明确提示当前界面禁止截图 | 同会话第 2 组，计数保持 1，新增 0 |
| NinjaTap 截图，普通 → 安全 → 恢复 | 3 + 3 + 1 次均返回画面，各组均能看到靶心。开启后图中组号与开关也已变化 | `773181db` 第 0–2 组，截屏和录屏回调均为 0 |
| UiAutomation 截图 | 普通页能看到靶心，安全窗口下靶心像素消失，关闭后恢复。单独标记共享内容敏感时仍可见 | `ccce99e6`，截至末次快照两类回调均为 0 |
| ADB shell 录屏，普通页 | 静止 3 秒解出 1 帧，慢拖期间 4 秒解出 90 帧，首末帧可采到橙色靶心 | `773181db` 第 3、7 组，未发生录屏可见性变化 |

系统键对照由 ADB 自动触发，和 `screencap` 直接抓帧、真人按实体组合键是不同试验。系统提示禁止截图由当时的 NinjaTap 核对帧确认，未读取系统相册。主试验的七次截图只统计 `plain*`、`secure*` 和 `restored`。另有 `gestures` 及 `key*` 四次界面核对，未混入七次分母。系统截图回调不能归因于事后核对帧。

安全窗口下的差异说明应分别验证**哪个采集端拿到了什么**和**系统报告了什么**。没有逆推单帧走的内部代码路径。shell 录屏不构成用户授权的 MediaProjection 阳性对照，本次未验证该通道下录屏可见回调及内容敏感保护效果。

## 无障碍与点击

`ccce99e6` 为单独的仪器测试，使用 [ProbeTest](../src/androidTest/java/com/ninjatap/observer/ProbeTest.java)，没有启用常驻服务。测试 APK 是刺激源，不能把它的 UiAutomation 能力算在普通观察端上。

- 初始无障碍关闭，1099 ms 收到开启状态变化，查询启用服务数仍为 0。API 33 服务变更监听已注册，未见对应回调。触摸探索关闭。
- 一次节点 ACTION_CLICK 得到一次已处理的语义请求和一次 `semantic` 点击。一次控件本地 `performClick()` 只记 `other` 点击。两者都没有触摸序列。无触摸的点击也可能来自键盘等途径。
- 截至 9168 ms 的快照，靶面节点构建 6 次，工具标记 6 次为真。设置无障碍数据敏感并清除测试端缓存后仍能查到节点。没有对非工具型服务做阻断验证。不能把 6 次节点构建算成 6 次用户操作。
- 四项保护分别开启和关闭一次，调用成功。未引入真实外部悬浮窗。该测试在仪器结束前写入最后快照，导出中无 stop 行，不推断后续状态。

## 输入

会话 `773181db` 的 30 条手势中，28 条为 NinjaTap，2 条为 ADB 对照。只有靶面内开始的手势进入分母。组按钮和防护开关不在内。所有 30 条均为触摸屏源 4098、finger、无直接或部分遮挡标记。未见语义点击请求，无障碍快照均关闭。

| 外部标签 | 数量 | 设备类别 | DOWN 核验成功 | UP 核验成功 |
|---|---:|---|---:|---:|
| tap / taps | 6 | internal | 6 | 6 |
| tap_exact | 5 | internal | 5 | 5 |
| long_press | 1 | internal | 1 | 1 |
| drag | 4 | internal | 4 | 1 |
| hold_drag | 4 | internal | 4 | 0 |
| slow_drag | 5 | internal | 5 | 5 |
| flick | 1 | internal | 1 | 1 |
| pinch | 2 | internal | 2 | 2 |
| ADB tap / swipe | 2 | virtual | 2 | 2 |

**误报与漏报**

- 28 次 NinjaTap 中有 21 次两个端点均核验成功，另 7 次 UP 返回 null。同一拖动命令也有不同结果。不能以核验通过排除自动化，也不能以 null 证明注入。ADB 两例显示虚拟设备且均通过核验，单靠虚拟设备规则会漏掉这里全部 NinjaTap 手势。
- 5 次精确点按在第 4、5 次提示同点连击。普通点按与批量点按 6 次均未提示。固定落点的辅助输入、坐标量化也可能触发。14 次满足条件的 NinjaTap 移动接触轴都有变化，恒定规则命中 0 次。不能把其余不适用的样本算成阴性。低分辨率或固定轴硬件可能误报。
- 系统回调、工具声明、设备类别、重复提示都无法给出操作意图。合法读屏和辅助输入同样可能触发。不应凭任一信号封禁用户。
- 本次没有现场真人。仓库[历史手指记录](../../docs/devices/DNY-NX9.md)有 62 ms 点按、压力约 1.17–7.87。本轮自动点按 35–87 ms，自动触摸压力范围与历史数据重叠。两次所用 App、采样和任务不同，历史值仅供参考。没有同协议真人分母，无法给出误报率、准确率或跨设备阈值。

## 操作次序

先按[构建与启动](../README.md)运行仪器对照，再单独从桌面入口打开观察页。以下是当次参数，复测必须按当前截图确定坐标，确认仅有自有测试页在前台。用 `ninjatap --json screenshot` 取画面，手势前加 `ninjatap --rotation 0`。本次靶心 C 为 (632,966)，路径 P 为 (350,810) 到 (910,1110)。每行结束按「下一组」。截图或录屏后至少等 2 秒。

| 组 | 主会话操作 |
|---|---|
| 0 / 1 / 2 | 普通、开启安全窗口、关闭安全窗口，分别截图 3、3、1 次 |
| 3 | 静止录屏 3 秒 |
| 4 | C 上 tap 两次，再用一次 taps 连点 C 四次 |
| 5 | C 上 tap_exact 五次，每次间隔小于 2 秒 |
| 6 | C 上 long_press 800 ms，依次沿 P 做 drag、slow_drag、flick、hold_drag 600 ms，然后以 C 为中心 pinch 410→140、140→410 |
| 7 | 录屏 4 秒，开始 1 秒后沿 P 做一次 slow_drag |
| 8 | 仅在靶面前台，ADB shell input tap C 和 swipe P 800 ms |
| 9 | 沿 P 做三次 hold_drag 600 ms |
| 10 | 沿 P 交替做 drag、slow_drag，各三次，进入组 11 后锁屏 |

录屏通过 `adb -d exec-out screenrecord --size 632x1368 --time-limit 4 --output-format=h264 -` 管道传给 FFmpeg 解码。静态组改为 3 秒。只统计帧数和中心像素，不保存视频。NinjaTap PNG 用 FFmpeg 的 `crop=1:1:632:966,format=rgb24` 在本机采样，仪器截图则在内存中判断靶心颜色。

重新打开观察页开始独立系统键会话。先核对普通页，进入组 1，执行 `adb -d shell input keyevent KEYCODE_SCREENSHOT`（35+）。查看记录后再用 NinjaTap 核对画面，等至少 5 秒。进入组 2，开启安全窗口，重复按键和核对，进入组 3 后关闭保护并锁屏。系统可能保存测试截图。

## 聊天与购物演练

在同一台荣耀手机上用新版观察端复测。与前面的靶面实验分别保留样本。见[两轮事件](scenes.jsonl)和[仪器输出](scenes-probe.txt)。运行 `python3 observer/report.py observer/evidence/scenes.jsonl` 可复核。该 Debug APK 的 SHA-256 为 `01f762425fe055fccf6b67caa1ab131e1adf72db9b47f6ed638ab14391fff85b`。

- `be2ed1ad` 是仪器测试。原靶面控制组完成后，直接在控件上执行语义动作，搜索「黄色路牌」命中一个会话，定位到林小满编号 24 的消息，发送模拟文字并检查本地回复。再搜索露营灯，加入购物车、增至两件，检查 178 元合计及结算后空车。返回码 -1，场景结束没有写入 stop 行。场景语义动作由测试代码直接调用，不能当成外部服务的操作证据。
- `c1c4f98c` 从桌面启动入口进入。NinjaTap 打开周末野餐局，向前翻阅，长按引用阿梨的集合通知，点输入框，使用 ADB 输入 9 个测试字符，再用 NinjaTap 发送。日志里抬手时滚动位移为 −1176 px，引用位置为 17。随后用 NinjaTap 返回并打开购物，选择出行分类，先后加购松塔露营灯和山谷帆布包，把灯增加至两件，模拟结算 3 件共 237 元。核对行为记录、重置模拟，确认未读总数恢复为 25，回到首页锁屏。
- 第二轮共 14 条场景手势，均为 NinjaTap，按下与抬起核验均通过。操作来源由外部操作记录确定。首页按钮、行为列表与系统返回不计入场景手势。两页均使用 NinjaTap 截图核对，第二轮系统截图与录屏状态回调均为 0。未在新页面复测实体按键、真实常驻服务、粘贴菜单或真人基线。

## 增强风控探针与动力学实测（2026-12-29）

在同一台 HONOR DNY-NX9（Android 16 / API 36）上复测增强后的风控探针、私有接口反射、硬件密钥证明与 IMU/动力学联动。样本见 [risk-signals.jsonl](risk-signals.jsonl) 与 [risk-probe.txt](risk-probe.txt)，运行 `python3 observer/report.py observer/evidence/risk-signals.jsonl` 可复核。该 Debug APK 的 SHA-256 为 `4b66d4c727adfe229fe6b6b72dca396d1eeeeb85d28c4a7993d6932c71ed0380`。

### 私有接口与环境探针在 Android 16 上的真实表现

| 探针类别 | 荣耀 DNY-NX9（API 36）实测结果 | 抗对抗 / 误报说明 |
|---|---|---|
| **Key Attestation（TEE）** | `status=ok`，链长 5，级别 `tee`，根证书 Google Key Attestation CA1，`deviceLocked=true`，`verifiedBootState=verified`，`osPatchLevel=202609` | 零权限可正常读出硬件签名 `RootOfTrust`；该设备环境下仍回报已锁定且 verified，说明仅靠本地离线读取无法排除底层 TEE/KernelSU 隐藏方案，生产风控需配合服务端证书链校验与吊销列表。 |
| **`SystemProperties` 反射** | `ok`：`ro.debuggable=0`、`ro.build.tags=release-keys`、`ro.boot.verifiedbootstate=green`、`init.svc.adbd=running`、`sys.usb.state=hisuite,mtp,mass_storage,adb` | API 36 仍允许普通应用读取可读系统属性；能清晰捕捉 `adbd` 运行与 USB ADB 状态。 |
| **Framework / Binder 反射** | `WindowManagerGlobal.getViewRootNames()` `ok`（`count=1`）；`View.getViewRootImpl()` `ok`（内部 `mWindowAttributes` 受限为 `None`）；`ServiceManager.checkService` `ok`（`input`/`SurfaceFlinger` `visible`，`adb` `null`）；`Display.getDisplayInfo` 与 `AccessibilityManager` 私有字段 `blocked` | 如实区分可访问与被 Android 16 非 SDK 限制拦截的接口，不绕过隐藏 API 限制。 |
| **沙箱 `/proc` 与路径 `errno`** | `TracerPid=0`、`seccomp=2`、`mapsHits=""`、`procNetTcp=denied`；`/data/adb`、`/data/adb/ksu`、`/data/adb/magisk` 均返回 `EACCES`；`/proc/self/mountinfo` 含 9 条只读荣耀 `/preas` OEM overlay（`suspiciousOverlayMounts=0`） | 经真机核对排除两类典型误报：GKI 原生存在的 `/debug_ramdisk`、荣耀原厂 `/preas` 只读 overlay，以及系统内建 `id=-1` 的 `Virtual` 键盘。 |
| **无障碍交叉核验** | 正常启动 `uiAutomationAnomaly=false`（8 项环境风险）；`09cbf4e6` 中 `UiAutomation` 接入后立即触发 `uiAutomationAnomaly=true`（`enabled=true` 且 `serviceCount=0`，升至 9 项） | 可在无私有权限下稳定捕捉 `UiAutomation` 注入态。 |

### NinjaTap vs ADB 动力学与 IMU 联动对照（会话 `4aba4d68`）

| 对照组 | 手势数 | 设备与核验 | IMU 联动 | 动力学与异常标记 |
|---|---:|---|---|---|
| **组 0：NinjaTap 点按**（`tap`×2、`taps`×3、`tap_exact`×5） | 10 | `internal (#6)`，`↓`/`↑` 10/10 `verified` | **10/10 `imu_still`**（`gyroPeak=0.0000`，倾角 2°） | 压力曲线 10/10 `bell`，但**亚像素均值 0.00**（全整数像素），`dup_timestamps` 10/10，`tap_exact` 第 4–5 次命中 `same_point_streak` |
| **组 1：NinjaTap 复合手势**（长按、拖/慢拖/快甩/按住拖、双指缩放×2） | 7 | `internal (#6)`，`↓` 7/7 `verified`，`↑` 5 `verified` / 2 `unverified` | **7/7 `imu_still`**（含 1.84 s / 92 样本的 `hold_drag`） | 压力曲线 7/7 `bell`、轨迹弯曲偏离 4–17 px、接触轴均为 `varying`，但 `dup_timestamps` 7/7、`unverified_up` 2/7 |
| **组 2：ADB 输入**（`input tap`、`input swipe`、`keyevent VOLUME_UP`） | 2 + 1 按键 | `virtual (#-1)`，`↓`/`↑` 2/2 `verified`；按键 `virtual` + `verified` | **2/2 `imu_still`** | 全面暴露：`virtual_device` 2/2、`zero_touch_major` 2/2（长轴 0.0 px）、`zero_duration_tap` 1/1（0 ms 点按）、`laser_straight` 1/1（偏离 0.0 px） |
| **组 3：风控探针页** | 1 | `internal (#6)`，`verified` | `imu_still` | 页面渲染与返回正常，`lock` 后正常落盘 `stop`（1661 帧中仅 3 帧掉帧，LTPO 120Hz↔60Hz 校准准确） |

**新增认识**：即使 NinjaTap 在 `evdev` 层模拟了 `internal` 设备、钟形压力曲线、接触椭圆变化与弯曲轨迹，在设备静止放置且无物理接触时，**IMU 零微震（`imu_still`）**、**点按零亚像素分布**、**长按/按住拖的 `UP` 核验失败**以及**环境层 ADB/调试/代理/侧载信号**仍会留下清晰的可观测特征。同时仍需注意：真人把手机平放硬桌面轻触时也可能出现低 IMU 幅度，上述指标用于风险分层与研究对照，不应单凭单一信号直接定性。
