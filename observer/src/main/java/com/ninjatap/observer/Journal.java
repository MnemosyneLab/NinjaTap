package com.ninjatap.observer;

import android.app.Activity;
import android.os.SystemClock;
import android.widget.Toast;

import org.json.JSONObject;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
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

    Journal(Activity owner) {
        this.owner = owner;
    }

    void add(String type, Object... fields) {
        Map<String, Object> row = new LinkedHashMap<>();
        row.put("run", run);
        row.put("ms", SystemClock.elapsedRealtime() - origin);
        row.put("event", type);
        for (int i = 0; i < fields.length; i += 2) row.put((String) fields[i], fields[i + 1]);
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
