# NinjaTap Agent 操作指南

适用于通过 CLI 或 MCP 操作已配对的 HONOR DNY-NX9。手机需要运行 NinjaTap 服务，截图和触控还需要亮屏。CLI 的 `ninjatap <命令> --help` 可查看参数。MCP 使用同名工具和命名参数。

## 默认操作循环

只检查连接时运行 `ninjatap --json status`，无需截图。服务返回 `screen_off` 表示连接成功但屏幕未亮。

1. 在私有临时目录中用 `ninjatap --json screenshot frame.png` 保存当前画面，直接看 PNG，并记下 JSON 中的 `rotation`。默认不做 OCR。需要辅助定位文字时用 `ninjatap screenshot --ocr frame.png` 或在 MCP 调用里传 `ocr: true`，获得每条可读文字的中心坐标。
2. 根据最新画面选择一个目标，普通按钮和卡片优先用 `ninjatap --rotation N tap X Y`，其中 N 是截图的方向值。小目标、贴近其他控件的目标或点位测试才用 `tap_exact`。坐标取自当前方向的原图，原点在左上角。桌面应用点图标本体，OCR 给出的应用名通常在图标下方。
3. 预计页面变化时，在动作后加 `--wait stable --screenshot after.png`，核对返回的画面再继续。连续几点只有在键盘布局或控件位置保持稳定时才用 `taps X1 Y1 X2 Y2 ...`。

若看到的是等比缩小的完整预览，可在手势前加 `--rotation N --view 宽x高`，按预览像素给坐标与双指间距。不要用于带边框或裁剪过的图片。OCR 坐标已经是原图像素，无需换算。显式开启 OCR 后，如果识别失败，仍会得到 PNG 和提示。

## 导航和触控

| 目标 | 命令 |
| --- | --- |
| 回桌面后打开应用 | `home`，截图定位应用图标，再 `tap X Y` |
| 关闭菜单、返回上一页 | `back`，再截图确认回到了哪一层 |
| 按用户要求锁屏 | `lock`，锁屏并关闭显示 |
| 按需亮屏解锁 | `unlock`，使用事先保存在手机 App 内的 6 位锁屏 PIN |
| 缓慢阅读信息流 | `slow_drag X1 Y1 X2 Y2`，从正文或卡片的空白处起手 |
| 快速翻页、甩动列表 | `flick X1 Y1 X2 Y2`，横滑从屏幕内侧起手以避开系统返回手势 |
| 拖动控件到指定位置 | `drag X1 Y1 X2 Y2`，到终点会稍作停留 |
| 打开长按菜单 | `long_press X Y MS`，根据画面选择菜单项 |
| 按住后连续拖动 | `hold_drag X1 Y1 X2 Y2 [MS]`，起点与左右屏幕边缘至少相距 140 px |
| 双指缩放 | `pinch CX CY START_GAP END_GAP`，间距单位是像素 |

## 搜索、复制和文件传输

- **短文本优先输入法**。能用一批（最多 32 键）输完的中文可优先试日月，按用户选择调整。把朱宇浩发布的原版 `riyue_v3.13.0.zip` 放在可执行文件旁或设置环境变量 `NINJATAP_RIYUE_ZIP` 指向它（CC BY-NC-ND 4.0）。手机需 Fcitx5 0.1.3 + Rime 同版日月·大明，中文原始排序、默认标点和上屏规则。临时切换后恢复原输入法。
- **日月输入**。在普通输入框确认焦点、竖屏深色小写 Rime (日) 键盘和空候选栏。可用 `plan_riyue '好的，收到。'` 离线查看键数。用最新原尺寸截图执行 `ninjatap --rotation 0 type_riyue before.png after.png '好的，收到。'`。MCP 传 `text` 和最新全帧的 `guard_frame`（取 `frame_id`）。支持首选汉字、中文逗号、句号、空格，一批最多 32 键。核对末帧每个字和候选栏后再继续。超时或部分输入先观察，避免重放。
- **长文本优先剪贴板**。英文数字混排、特殊标点、非首选字或布局不匹配也可选 `write_clipboard --stdin`，这会替换剪贴板。长按输入框选「粘贴」，截图核对。需保留剪贴板时用当前输入法看清候选再手选。遵守应用限制，凭证和安全输入交给用户。
- **复制手机上的可见文字**。用 `hold_drag` 选中一段文字，截图核对选区，点「复制」，再用 `read_clipboard` 取回纯文本。看到空输出时，结合退出码区分空剪贴板和读失败。
- **把 App 保存的图片传回电脑**。用 App 自带的「保存」，确认保存成功。回桌面打开「文件」或相册，在最近项目里找到对应的缩略图，打开文件信息取得完整手机路径。然后执行 `ninjatap pull '/sdcard/DCIM/手机显示的文件名.jpg' './saved.jpg'`。这会下载已保存的文件。作者关闭下载时，可以改选允许保存的笔记。
- **把电脑文件传到手机**。例如 `ninjatap push './photo.jpg' '/sdcard/Pictures/photo.jpg'`。手机端支持共享存储，包括 `/sdcard/` 和 `/storage/emulated/0/`。目的地父目录须已存在，已有文件受保护。上传媒体后等待 Android 刷新索引，再从相册或目标 App 确认。

## 遇到异常

- 使用 NinjaTap 技能执行用户交代的手机任务时，遇到 `screen_off` 或锁屏，可以按需直接调用 `unlock`，无需逐次询问。成功后重新截图。仅检查连接时保持原有屏幕状态。
- 解锁失败后先查 `status`，亮屏时截图确认。若仍在锁屏，等超时、设备忙或键盘暂不可用等问题缓解后按需重试。若手机提示 PIN 错误、限制尝试或返回 `screen_pin_reset_required`，请用户在手机上核对 PIN 并按提示处理。
- 新版手机端会在发送控制命令前按需唤醒 Java 进程。`screen_bridge_ready_timeout` 表示尚未发出命令。`screen_bridge_result_timeout`、写入失败或中途断开时，动作可能已生效，先确认结果，避免重复输入。只有显示状态的 `screen_off` 无法证明系统已经锁定。
- 遇到 `rotation` 或 `rotation_changed` 时，等方向稳定后重新截图定位。
- 触控返回 `contact` 或 `device busy` 时，等现有操作结束，再根据新画面决定下一步。网络在操作途中断开时，动作可能已经发生。先重连并截图确认，尤其注意发送、删除和其他有副作用的操作。
- 遇到验证码、登录挑战、授权或条款确认，交给用户处理。只执行用户已授权的操作。

## 内存截图与局部预览

`screenshot --no-save` 将 PNG 写入标准输出（`--json` 时为 `png` 字段的 Base64）。`screenshot --ocr-only` 只返回识别结果。二者均不写文件。普通模式向标准输出写 PNG 时，OCR 和动作结果文字单独写到标准错误。MCP 省略 path 即可，`ocr_only` 可省去图片。

`screenshot --region 0,300,1264,1800 --width 632 preview.png` 先裁剪再等比缩小，不放大。区域按原图的 x,y,宽,高 指定。JSON 和 MCP 结构化结果里的 width/height 仍是全屏尺寸，preview 记录输出尺寸和原图区域。裁剪图上的位置要乘以区域尺寸与输出尺寸之比再加起点偏移，不能对裁剪图直接使用 --view。

`ninjatap --json screenshot --ocr-only --region 0,300,1264,1800` 只输出完整落在选区内的文字。Mac 在原始全帧上识别再过滤，缩略图不影响识别精度。每个元素有原图坐标 cx、cy、box（x、y、width、height）和 Vision 给出的 confidence。相交文字框保留为独立结果，id 只在本次结果中有效。

## 动作后观察

手势、back、home 后可加 `--wait changed`（看到变化就返回）或 `--wait stable`（相对操作前有变化且连续画面稳定）。例子：`ninjatap --json --rotation 0 tap 410 980 --wait stable --timeout 4000 --expect-text 设置 --screenshot after.png`。按本次截图选择坐标。只传输出参数也会等待 stable。未指定 `--screenshot` 且未传 `--no-save` 时，CLI 只输出状态文字或 JSON，不向标准输出写二进制 PNG；需要内存输出 PNG 时显式加 `--no-save`。可用 `--region` 同时限定观察与输出区域，避开活动视频和时钟。正文未必随动画结束而就绪，`--expect-text` 还要求在选区内的某个 OCR 框里找到指定子串。

MCP 直接给动作传 wait、timeout_ms、expect_text、screenshot、region 等可选字段。观察超时默认 3000 毫秒（上限 60000），从输入完成后开始。JSON 的 after 包含 state、changed、stable 和 frames。超时且已有画面时仍返回最后一帧，state 为 timeout，CLI 退出码 3，MCP 标记错误。如果连第一帧都没拿到则返回观察错误。动作可能已生效，不要自动重试。

## 点击前验证

`ninjatap --rotation 0 tap 410 980 --guard before.png --target-region 260,900,380,180 --target-text 设置` 用上一张原始全帧和当时的方向验证 tap 或 tap_exact。不要把裁剪图或缩略图当作参考文件。目标区域可省略，默认以落点为中心取约 241×129 像素。可选的 --target-text 要求区域内有且只有一个完整文字框精确匹配，且点击中心落在框内。OCR 后会再截图复核。校验与动作后观察可组合，--region 只限制动作后的画面。

MCP 用最近一次未裁剪截图的结构化 frame_id 传给 guard_frame，可加 target_region、target_text，使用全屏原图坐标。会话只保留最近一次未裁剪图片作为参考，新的成功截图或执行动作会使旧标识失效。stale_frame 表示点击未执行，请重新截图定位。相似画面不能证明控件身份，截图到触摸之间仍可能变化，不自动改点新位置。

## 纵向滚动和相邻画面去重

在 drag、slow_drag 或 flick 后加 `--scroll`，MCP 传 scroll=true。例子：`ninjatap --json --rotation 0 drag 600 1800 600 900 --scroll --region 0,400,1264,1900 --ocr-only`。用真实正文区域排除工具栏，单次翻页要保留部分上下文。测量要求画面稳定，不与 --wait changed 同用。静止也会返回结果。

scroll.state 为 moved 时，delta_y 是内容在新画面中的纵向位移（向上为负）。overlap 是估算滚动区域的重叠比例，new_region 为新露出部分的原图坐标。--new-only（MCP new_only=true）隐含 --scroll，移动可靠时仅返回新区域加接缝处最多 64 像素的上下文。--scroll 配合 OCR 时，按文字和预计位置去除与上一帧重合的文字。未变化 unchanged 不代表到底。信息不足、重复纹理、冲突或观察超时返回 uncertain，保留整个请求区域，不做去重。不做跨频道或跨会话的语义合并。
