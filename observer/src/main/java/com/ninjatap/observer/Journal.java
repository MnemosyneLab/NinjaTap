package com.ninjatap.observer;

import android.app.Activity;
import android.os.SystemClock;
import android.widget.Toast;

import org.json.JSONObject;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.ArrayDeque;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.UUID;
import java.util.concurrent.Executor;
import java.util.concurrent.Executors;

/** App-private JSON Lines. One writer across activity recreations; no external data or logcat. */
final class Journal {
    private static final Executor WRITER = Executors.newSingleThreadExecutor();
    private final String run = UUID.randomUUID().toString().substring(0, 8);
    private final long origin = SystemClock.elapsedRealtime();
    private final Activity owner;
    private boolean failed;
    final ArrayDeque<String> recent = new ArrayDeque<>();
    String page = "lab";
    int group;

    Journal(Activity owner) {
        this.owner = owner;
    }

    void add(String type, Object... fields) {
        Map<String, Object> row = new LinkedHashMap<>();
        row.put("run", run);
        row.put("ms", SystemClock.elapsedRealtime() - origin);
        row.put("event", type);
        row.put("page", page);
        row.put("mark", group);
        for (int i = 0; i < fields.length; i += 2) row.put((String) fields[i], fields[i + 1]);
        String summary = switch (type) {
            case "gesture" -> row.get("kind") + " · " + row.get("durationMs") + " ms · "
                    + row.get("device") + " · IMU " + row.get("imuState")
                    + "\n核验 ↓ " + row.get("down") + "   ↑ " + row.get("up")
                    + (row.get("anomalies") != null && !String.valueOf(row.get("anomalies")).isEmpty()
                    ? "\n标记: " + row.get("anomalies") : "");
            case "behavior" -> row.get("action") + (row.containsKey("value")
                    ? "  ·  " + row.get("value") : "");
            case "semanticRequest" -> "语义请求 · " + row.get("target") + "  #" + row.get("actionId");
            case "capture" -> "系统截屏回调";
            case "recording" -> "录屏状态 · " + row.get("state");
            case "environment" -> "环境探针 · 风险项 " + row.get("findingCount")
                    + (row.get("findings") != null && !String.valueOf(row.get("findings")).isEmpty()
                    ? "\n" + row.get("findings") : "");
            case "attestation" -> "硬件密钥证明 · " + row.get("status")
                    + " · locked=" + row.get("deviceLocked") + " · " + row.get("verifiedBootState");
            case "displayChange" -> "显示变更 · " + row.get("op") + " #" + row.get("displayId") + " " + row.get("name");
            case "inputDeviceChange" -> "输入设备变更 · " + row.get("op") + " #" + row.get("deviceId") + " " + row.get("name");
            case "keyEvent" -> "按键 · " + row.get("keyCode") + " · " + row.get("device") + " · " + row.get("verified");
            case "mark" -> "下一组";
            case "page" -> "进入页面";
            case "start" -> "开始观测";
            default -> null;
        };
        if (summary != null && !page.equals("history")) {
            String title = switch (page) {
                case "lab" -> "观察室";
                case "inbox" -> "消息列表";
                case "chat" -> "聊天";
                case "shop" -> "小集市";
                case "product" -> "商品详情";
                case "cart" -> "购物车";
                case "receipt" -> "模拟订单";
                case "probes" -> "风控探针";
                default -> page;
            };
            recent.addFirst(row.get("ms") + " ms   ·   " + title + "   ·   组 " + group + "\n" + summary);
            if (recent.size() > 60) recent.removeLast();
        }
        WRITER.execute(() -> {
            if (failed) return;
            try {
                File file = new File(owner.getFilesDir(), "events.jsonl");
                if (file.length() > 256 * 1024
                        && !file.renameTo(new File(owner.getFilesDir(), "previous.jsonl"))) {
                    throw new IOException("rotation");
                }
                try (FileOutputStream out = new FileOutputStream(file, true)) {
                    out.write((new JSONObject(row) + "\n").getBytes(StandardCharsets.UTF_8));
                }
            } catch (IOException | RuntimeException e) {
                failed = true;
                owner.runOnUiThread(() -> Toast.makeText(owner, "记录写入失败，请检查存储空间",
                        Toast.LENGTH_LONG).show());
            }
        });
    }
}
