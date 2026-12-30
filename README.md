# NinjaTap

在一台已有 KernelSU 的 HONOR DNY-NX9 上试验本机控制。电脑上的 Agent 可以通过 CLI 或 MCP 操作手机。手机上的 App 开启后台的截图和触控服务。

当前只针对这一台机器。

## 文档

- [NinjaTap Skill](skills/ninjatap/SKILL.md) · 让 Codex 通过 CLI 操作已配对的手机
- [Agent 操作指南](host/cmd/ninjatap/guide.md) · CLI 和 MCP 的常见操作、推荐默认值和错误恢复
- [架构设计](docs/design/NinjaTap.md)
- [输入观察室](observer/README.md) · 独立无 root 检测 App，含[模拟聊天与购物任务](observer/README.md#聊天与购物演练)和[荣耀真机对照结果](observer/evidence/README.md)
- [DNY-NX9 实测](docs/devices/DNY-NX9.md)：屏幕、触摸轴，以及真实点击、拖动、缩放时应用读到的压力和接触面积
- [操作这台手机](docs/operating.md)：通过 MCP 操作时已经踩过的坑

## 手机

`android/` 是控制 App，包名 `com.ninjatap.player`。在 KernelSU 里允许它的 root。打开后设置端口、令牌和绑定地址，点开启。通知栏会留下监听地址。点停止就结束服务。重启后需要再点一次开启。

App 拉起的是 `phone/` 里的播放程序。它提供 `GET /screencap` 和 `POST /inject`，把像素乘 8 后写入 `/dev/input/event6`。

`touchtest/` 是测量页，用来记录 `MotionEvent`。它不需要 root。

### 远程锁屏与解锁

在手机 App 的「设置」→「远程锁屏与解锁」里保存当前 6 位锁屏 PIN，再到「控制」页开启服务。电脑上的 CLI 和 MCP 都可以用 `lock` 和 `unlock`。两条命令通过 Wi-Fi 上的配对 HTTPS 连接和手机端 KernelSU 执行，解锁适配 HONOR DNY-NX9 的系统锁屏。

PIN 由 Android Keystore 加密，电脑只发锁屏或解锁指令。手机点亮后向系统 PIN 界面发送数字键，确认已解锁才返回成功。一次输入未能确认成功时，先手动解锁，在手机上核对 PIN 设置后重启 NinjaTap 服务。手机重启后，先手动解锁并开启 NinjaTap 服务。

当 Rust 播放器暂时联系不上 App 内的屏幕控制线程时，会向本应用发送一次显式唤醒广播并重新检查连接。广播本身不执行锁屏或解锁。已发送的命令不会自动重放。若出现 `screen_bridge_result_timeout`，动作可能已执行，请先核对手机状态。详细错误码和日志见[屏幕控制与唤醒](docs/design/NinjaTap.md#屏幕控制与唤醒)。

### 荣耀手机 Release 签名与升级

荣耀手机已安装发布签名的 NinjaTap。Debug 包无法保留数据覆盖安装。遇到 `INSTALL_FAILED_UPDATE_INCOMPATIBLE` 时先核对证书，不要卸载或清除应用数据。

在仓库根目录执行以下命令。此处使用本机的 Gradle 8、Android SDK 36、Build Tools 35.0.0、NDK 和 Rust ARM64 目标。Gradle 会复制第一步生成的播放器。

```bash
export ANDROID_HOME="$HOME/Library/Android/sdk"
export PATH="/opt/homebrew/opt/rustup/bin:$PATH"
export CC_aarch64_linux_android=/opt/homebrew/share/android-ndk/toolchains/llvm/prebuilt/darwin-x86_64/bin/aarch64-linux-android36-clang
export AR_aarch64_linux_android="$(dirname "$CC_aarch64_linux_android")/llvm-ar"
(cd phone && cargo build --locked --release --target aarch64-linux-android) &&
  /opt/homebrew/opt/gradle@8/bin/gradle -p android :app:assembleRelease &&
  bash android/sign-release.sh
```

在本机的 `android/.signing-name` 中保存一行密钥库文件名（去掉 `.jks` 后缀），同时用作钥匙串账户名。此文件由 Git 忽略。[签名脚本](android/sign-release.sh) 从 `~/.android/` 加载密钥库，从 macOS 钥匙串服务 `com.ninjatap.player.release` 读取口令，读取失败时提示隐藏输入。密钥库和私钥使用同一口令，通过标准输入传给 `apksigner`。请单独备份密钥库和口令。

脚本仅在 APK 对齐、签名和发布证书 SHA-256 均验证通过后更新 `build/artifacts/NinjaTap-arm64-release.apk`。仅核对已有包可运行 `bash android/sign-release.sh --verify APK文件路径`，无需口令。

确认本次签名成功且 `adb devices -l` 只有一台已授权的荣耀手机后，执行 `adb install -r build/artifacts/NinjaTap-arm64-release.apk`。打开 NinjaTap，点击「开启服务」，用 `ninjatap --json status` 检查 Wi-Fi 连接。

## 电脑

`host/` 用 Go 1.25 或更高版本构建。CLI 和 stdio MCP 共用一个可执行文件，运行时无需 Python 或 Swift 编译器。macOS 默认通过 cgo 调用 Vision 做可选的中英文 OCR，构建时需要 Xcode 命令行工具。其他平台或 `CGO_ENABLED=0` 构建仍支持截图和控制，显式请求 OCR 时会提示不可用。

在仓库根目录执行以下命令。将 `host/bin` 加入 PATH 后，其他目录也能直接使用 CLI。

```bash
go -C host build -trimpath -o bin/ninjatap ./cmd/ninjatap
export PATH="$PWD/host/bin:$PATH"
ninjatap --help
```

升级时保留原来的 `.env`，重新构建并重启 MCP 服务即可。使用旧版 MCP 配置的客户端需要改为下文的 `ninjatap mcp`。

### 首次配对

用新版 App 启动服务。手机会生成证书并保存在 App 私有目录，重启服务后继续使用同一张。在底栏「配对」页可以分别复制地址和指纹，也可以一键复制完整配置。把这三个值写入项目根目录的 `.env`：

```dotenv
NINJATAP_URL=https://192.0.2.10:8787
NINJATAP_TLS_FINGERPRINT=<手机屏幕上显示的 64 位十六进制指纹>
NINJATAP_SECRET=<手机 App 的访问令牌>
```

CLI 和 MCP 在发送令牌前确认本次 TLS 连接的证书指纹。手机更换 Wi-Fi 地址时只需更新 URL。App 数据被清除或证书被更换后，请在手机屏幕上核对新指纹再更新配置。

### CLI

按上文构建的 CLI 和 MCP 会跟随可执行文件的符号链接，读取对应仓库根目录的 `.env`，不会搜索工作目录。若把二进制复制到其他位置，请用 `ninjatap --env-file /path/to/NinjaTap/.env status` 或设置 `NINJATAP_ENV_FILE`。三个配对环境变量分别覆盖文件中的值。请将 `.env` 权限设为 `600`。Git 已忽略此文件。

```bash
ninjatap guide
ninjatap --help
ninjatap status
ninjatap --json status
ninjatap screenshot ./screen.png
ninjatap --json screenshot ./screen.png
ninjatap back
ninjatap home
ninjatap lock
ninjatap unlock
ninjatap tap 410 980
ninjatap tap_exact 410 980
ninjatap taps 410 980 520 980
ninjatap long_press 410 980 700
ninjatap hold_drag 410 980 820 1120
ninjatap drag 410 980 820 1120
ninjatap slow_drag 410 980 820 1120
ninjatap flick 410 980 820 1120
ninjatap pinch 630 1300 300 600
ninjatap read_clipboard
ninjatap write_clipboard '要粘贴的文字'
printf '%s' '也可以从标准输入读取' | ninjatap write_clipboard --stdin
```

`status` 只请求屏幕状态，不截图。亮屏时返回尺寸和方向，灭屏时返回 `ok screen_off`，两者都表示连接成功。全局选项放在命令前。使用 `--json` 时结果写入标准输出，错误以 `{"error":"..."}` 写入标准错误。截图结果包含全帧的 `width`、`height` 和 `rotation`，写文件时还会返回 `path`。可选的 OCR 结果在 `elements` 中，识别失败时有 `warning`。

按图操作时，建议将截图结果中的 `rotation` 传给手势。如果在两次调用之间旋转了手机，播放器会拒绝执行。下面三条命令示范同一目标的不同坐标来源，请按实际画面选择操作。

```bash
# 直接使用原图像素，假设截图 rotation 为 0
ninjatap --rotation 0 tap 410 980
# 同一张全帧图等比缩小到 632×1368 后，使用预览坐标
ninjatap --rotation 0 --view 632x1368 tap 205 490
# 仅在需要辅助定位文字时识别原图
ninjatap --json screenshot --ocr ./labels.png
```

`--view` 适用于缩小后的完整截图，坐标和双指间距均以预览像素计算。裁剪、边框或留白会影响换算，请使用原图。MCP 会沿用本次会话中最近一次成功截图的方向。

`screenshot` 默认只把全帧 PNG 写到指定路径，并在标准输出打印保存位置。加上 `--ocr` 才会识别文字并打印中心坐标。OCR 失败时仍会保存 PNG，并打印识别失败提示。旧参数 `--no-ocr` 仍可用，但不能与 `--ocr` 同时使用。坐标以当前截图左上角为原点，竖屏为 1264×2736，横屏为 2736×1264。改变方向后重新截图再点按。命令成功时退出码为 0，运行错误写到标准错误并返回 1，参数或连接配置缺失时返回 2。`read_clipboard` 原样输出纯文本，空剪贴板的输出为空。

`long_press` 和 `hold_drag` 的按住时长最多 10000 毫秒。双指缩放的完整轨迹要能放进屏幕。截图、触控和剪贴板可以并行，每类同时最多执行一个请求。同类请求重叠时返回 `device busy`。

### 在电脑上核对画面

以下选项按需启用。原来只执行手势的命令仍然只执行一次手势。手机继续通过现有接口传回全帧，裁剪、缩放、OCR 和帧间比较都在电脑上完成。示例中的方向、区域和坐标要按实际画面替换。

```bash
# 保存原图，再核对页面和点击位置，等待画面发生变化且稳定
ninjatap --json screenshot before.png
ninjatap --json --rotation 0 tap 410 980 --guard before.png \
  --target-region 260,900,380,180 --wait stable --timeout 4000 --screenshot after.png

# 在内存中裁剪并等比缩小，或只读取正文区域的文字
ninjatap --json screenshot --no-save --region 0,400,1264,1900 --width 632
ninjatap --json screenshot --ocr-only --region 0,400,1264,1900

# 测量纵向位移，保存新露出的区域和少量上下文
ninjatap --json --rotation 0 drag 600 1800 600 900 --region 0,400,1264,1900 \
  --scroll --new-only --ocr --screenshot next.png
```

- `--guard` 需要原尺寸全帧 PNG 和当时的 `--rotation`，适用于 `tap` 和 `tap_exact`。可用 `--target-text` 要求点击位置有唯一匹配的完整文字框。收到 `stale_frame` 时没有执行点击，请重新截图定位。
- `--wait changed` 在首次变化后返回，`--wait stable` 还要等画面稳定。也可用 `--expect-text` 等待一段文字。传入动作后输出选项时默认等稳定，时限为 3000 毫秒。超时且已有画面时返回最后一帧，`after.state` 为 `timeout`，退出码为 3。动作已经执行，先核对结果再决定下一步。
- `--no-save` 和未指定路径的动作后截图使用标准输出。JSON 模式返回 Base64 编码的 `png`，普通模式直接输出 PNG 字节，说明文字写到标准错误。`--ocr-only` 省略图片。`--region` 按原图的 x、y、宽、高指定区域，`preview` 记录输出尺寸和来源区域。OCR 提供中心点、`box` 和 `confidence`，只返回完整落入区域的文字框。
- `--scroll` 按相邻两帧估算滚动距离和重叠比例，内容上移时 `delta_y` 为负。启用 OCR 后按位置和文字去重。`--new-only` 只在位移可信时裁剪，`uncertain` 时保留整个请求区域。`unchanged` 仅表示画面未变。

更多参数和边界情况见 [操作指南](host/cmd/ninjatap/guide.md)。

### 文件互传

手机播放程序直接读写共享存储。使用 `/sdcard/…`、`/storage/emulated/0/…` 或相对于共享存储的文件路径。传输走同一条 Wi‑Fi HTTPS 连接。两端的目标父目录须已存在，目标文件已存在时会报错。

上传完成后会通知 Android 更新媒体索引。要让相册能发现图片，上传到 `/sdcard/Pictures/` 或 `/sdcard/DCIM/`。目标 App 的照片访问权限仍由 Android 管理。

```bash
ninjatap pull '/sdcard/Pictures/保存的图片.jpg' ./saved.jpg
ninjatap push ./photo.jpg '/sdcard/Download/photo.jpg'
```

### Codex Skill

在仓库根目录将 [Skill](skills/ninjatap/SKILL.md) 链接到 Codex 技能目录，让新会话可以用 `$ninjatap`。确保 Codex 的 PATH 能找到上述二进制文件。Skill 可以独立使用 CLI，无需登记 MCP。

```bash
mkdir -p "${CODEX_HOME:-$HOME/.codex}/skills"
ln -s "$PWD/skills/ninjatap" "${CODEX_HOME:-$HOME/.codex}/skills/ninjatap"
```

### MCP

在 Cursor 里登记这个服务。如果已有旧配置里的 `env`，把三个值都更新为配对后的配置，或移除整个 `env` 让服务读取项目的 `.env`。

```json
{
  "mcpServers": {
    "ninjatap": {
      "command": "/path/to/NinjaTap/host/bin/ninjatap",
      "args": ["mcp"]
    }
  }
}
```

MCP 提供同名的触控、导航、剪贴板和文件工具。`screenshot` 默认只返回全帧 PNG，也可以把这一帧写到绝对路径。传入 `ocr: true` 才会同时识别文字并返回其中心点。OCR 失败时仍返回 PNG 和错误提示。旧参数 `no_ocr: true`（关闭）和 `no_ocr: false`（开启）仍可用，但不能与 `ocr` 同时传入。短文本优先用输入法，长文本或中英数字混排优先用剪贴板再粘贴。参见[日月配置、CLI/MCP 与真机验收](docs/riyue.md)。选中一段可见文字用 `hold_drag`。连续几点用 `taps`，见 [操作这台手机](docs/operating.md)。

MCP 的截图和动作后观察可传 `region`（含 `x`、`y`、`width`、`height`）、`width` 或 `ocr_only`。把最近一帧未裁剪图片的 `structuredContent.frame_id` 传给 `tap` 或 `tap_exact` 的 `guard_frame` 做点击前校验。手势、`back` 和 `home` 支持 `wait`、`timeout_ms`、`expect_text` 和 `screenshot`。`drag`、`slow_drag` 和 `flick` 另支持 `scroll` 和 `new_only`。同一 MCP 会话内，截图、手势、导航和锁屏控制互斥，重叠时返回 `device busy`。

Agent 可以离线运行 `ninjatap guide`，或通过 MCP 读取资源 `ninjatap://guide`。

修改工具、指南或 OCR 实现后，重新构建并在客户端重启服务，确认工具列表包含 `status` 在内的 19 个工具。旧会话可能需要重新打开。

## 开发与验证

```bash
go -C host test -race ./...
go -C host vet ./...
CGO_ENABLED=0 go -C host test ./...
```

自动化测试使用临时 HTTPS 服务和 stdio 子进程，无需手机。真机验证从 `ninjatap status` 和 `ninjatap --json screenshot ./frame.png` 开始。避免把截图、令牌、剪贴板内容加入版本控制。
