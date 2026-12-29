package com.ninjatap.observer;

import android.annotation.SuppressLint;
import android.app.Activity;
import android.os.Bundle;
import android.view.View;
import android.view.WindowInsets;
import android.view.WindowManager;
import android.widget.CompoundButton;
import android.widget.TextView;
import android.widget.FrameLayout;
import android.widget.Toast;

import java.util.function.Consumer;

import static android.os.Build.VERSION.SDK_INT;

public final class ObserverActivity extends Activity {
    Journal log;
    Signals signals;
    private ProbePad pad;
    Scenes scenes;

    @Override protected void onCreate(Bundle state) {
        super.onCreate(state);
        setContentView(R.layout.observer);
        if (SDK_INT >= 30) {
            getWindow().setDecorFitsSystemWindows(false);
            findViewById(R.id.page).setOnApplyWindowInsetsListener((v, insets) -> {
                var bars = insets.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout()
                        | WindowInsets.Type.ime());
                v.setPadding(bars.left, bars.top, bars.right, bars.bottom);
                return insets;
            });
        }
        pad = findViewById(R.id.pad);
        scenes = new Scenes(this);
        ((FrameLayout) findViewById(R.id.page)).addView(scenes);
        findViewById(R.id.chat).setOnClickListener(v -> scenes.chat.inbox());
        findViewById(R.id.shop).setOnClickListener(v -> scenes.shop.catalog());
        findViewById(R.id.history).setOnClickListener(v -> scenes.history());
        if (SDK_INT >= 33) {
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(
                    android.window.OnBackInvokedDispatcher.PRIORITY_DEFAULT, this::navigateBack);
        }
        findViewById(R.id.mark).setOnClickListener(v -> {
            pad.newSeries(pad.mark + 1);
            log.group = pad.mark;
            signals.snapshot("mark");
            signals.checkpoint("mark", pad.mark);
        });
        policy(R.id.secure, "secure", checked -> {
            int flag = WindowManager.LayoutParams.FLAG_SECURE;
            if (checked) getWindow().addFlags(flag);
            else getWindow().clearFlags(flag);
        });
        if (SDK_INT < 31) findViewById(R.id.overlay).setEnabled(false);
        else policy(R.id.overlay, "overlay", value -> getWindow().setHideOverlayWindows(value));
        if (SDK_INT < 34) findViewById(R.id.accessSensitive).setEnabled(false);
        else policy(R.id.accessSensitive, "accessSensitive",
                value -> pad.setAccessibilityDataSensitive(value
                        ? View.ACCESSIBILITY_DATA_SENSITIVE_YES : View.ACCESSIBILITY_DATA_SENSITIVE_AUTO));
        if (SDK_INT < 35) findViewById(R.id.contentSensitive).setEnabled(false);
        else policy(R.id.contentSensitive, "contentSensitive",
                value -> pad.setContentSensitivity(value
                        ? View.CONTENT_SENSITIVITY_SENSITIVE : View.CONTENT_SENSITIVITY_AUTO));
    }

    // Legacy devices only. API 33+ registers with the platform dispatcher in onCreate.
    @SuppressLint("GestureBackNavigation")
    @Override public void onBackPressed() {
        navigateBack();
    }

    private void navigateBack() {
        if (scenes.getVisibility() == View.VISIBLE) scenes.back();
        else finish();
    }

    private void policy(int id, String name, Consumer<Boolean> change) {
        CompoundButton button = findViewById(id);
        button.setOnCheckedChangeListener((v, checked) -> {
            try {
                change.accept(checked);
                log.add("policy", "name", name, "requested", checked, "call", "ok");
            } catch (RuntimeException e) {
                button.setChecked(!checked);
                log.add("policy", "name", name, "requested", checked, "call", "error");
                Toast.makeText(this, "设置失败，防护状态未知", Toast.LENGTH_SHORT).show();
            }
        });
    }

    @Override protected void onStart() {
        super.onStart();
        log = new Journal(this);
        signals = new Signals(this, log, this::render);
        pad.newSeries(0);
        scenes.start();
        signals.start();
        log.add("policies", "secure", checked(R.id.secure), "overlay", checked(R.id.overlay),
                "accessSensitive", checked(R.id.accessSensitive), "contentSensitive", checked(R.id.contentSensitive));
    }

    private Boolean checked(int id) {
        CompoundButton button = findViewById(id);
        return button.isEnabled() ? button.isChecked() : null;
    }

    @Override protected void onStop() {
        signals.stop(pad.mark);
        super.onStop();
    }

    @SuppressLint("SetTextI18n")
    void render() {
        String shots = switch (signals.capture) {
            case "listening" -> signals.shots + " 次";
            case "unsupported" -> "不支持";
            default -> "注册失败";
        };
        String recording = switch (signals.recording) {
            case "visible" -> "可见";
            case "notVisible" -> "不可见";
            case "unsupported" -> "不支持";
            case "error" -> "注册失败";
            default -> "未知";
        };
        scenes.status(shots);
        TextView screen = findViewById(R.id.screen);
        String transitions = signals.recordingListening() ? " · " + signals.changes + " 次回调" : "";
        screen.setText("API " + SDK_INT + "    截屏回调 " + shots + "\n录屏可见性    " + recording + transitions);
        ((TextView) findViewById(R.id.result)).setText(pad.result);
        ((TextView) findViewById(R.id.detail)).setText(pad.detail);
        ((TextView) findViewById(R.id.environment)).setText("环境 " + signals.environment);
        ((TextView) findViewById(R.id.interactions)).setText("靶面点击 " + signals.clicks
                + "   语义点击请求 " + signals.actions + "   节点构建 " + signals.nodes);
    }
}
