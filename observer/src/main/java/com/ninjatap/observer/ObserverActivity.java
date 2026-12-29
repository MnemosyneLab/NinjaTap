package com.ninjatap.observer;

import android.annotation.SuppressLint;
import android.app.Activity;
import android.os.Bundle;
import android.view.KeyEvent;
import android.view.View;
import android.view.WindowInsets;
import android.view.WindowManager;
import android.widget.CompoundButton;
import android.widget.FrameLayout;
import android.widget.TextView;
import android.widget.Toast;

import java.util.Map;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.function.Consumer;

import static android.os.Build.VERSION.SDK_INT;

public final class ObserverActivity extends Activity {
    private static final ExecutorService PROBE_EXEC = Executors.newSingleThreadExecutor();
    Journal log;
    Signals signals;
    SensorMonitor sensors;
    EnvironmentProbe.Report envReport;
    private ProbePad pad;
    Scenes scenes;
    private int probeGeneration;
    private boolean started;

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
        sensors = new SensorMonitor(this);
        scenes = new Scenes(this);
        ((FrameLayout) findViewById(R.id.page)).addView(scenes);
        findViewById(R.id.chat).setOnClickListener(v -> scenes.chat.inbox());
        findViewById(R.id.shop).setOnClickListener(v -> scenes.shop.catalog());
        findViewById(R.id.probes).setOnClickListener(v -> scenes.probes());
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

    @Override public boolean dispatchKeyEvent(KeyEvent event) {
        if (signals != null) signals.recordKeyEvent(event);
        return super.dispatchKeyEvent(event);
    }

    @Override public void onWindowFocusChanged(boolean hasFocus) {
        super.onWindowFocusChanged(hasFocus);
        if (signals != null) signals.recordFocusChange(hasFocus);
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
                Map<String, Object> vr = PrivateProbe.viewRootFlags(getWindow().getDecorView());
                log.add("policy", "name", name, "requested", checked, "call", "ok",
                        "viewRootSecure", vr.get("secureFlag"));
            } catch (RuntimeException e) {
                button.setChecked(!checked);
                log.add("policy", "name", name, "requested", checked, "call", "error");
                Toast.makeText(this, "设置失败，防护状态未知", Toast.LENGTH_SHORT).show();
            }
        });
    }

    @Override protected void onStart() {
        super.onStart();
        started = true;
        log = new Journal(this);
        signals = new Signals(this, log, this::render);
        pad.newSeries(0);
        scenes.start();
        sensors.start();
        signals.start();
        log.add("policies", "secure", checked(R.id.secure), "overlay", checked(R.id.overlay),
                "accessSensitive", checked(R.id.accessSensitive), "contentSensitive", checked(R.id.contentSensitive));
        getWindow().getDecorView().post(() -> {
            if (started) refreshEnvironmentProbe("start");
        });
    }

    void refreshEnvironmentProbe(String reason) {
        final int gen = ++probeGeneration;
        final Journal activeLog = log;
        final View decor = getWindow().getDecorView();
        // Collect fast UI-attached & non-blocking parts immediately, then run KeyAttestation off-thread.
        EnvironmentProbe.Report quick = EnvironmentProbe.collect(this, decor, false);
        envReport = quick;
        render();
        PROBE_EXEC.execute(() -> {
            KeyAttestation.Result att = KeyAttestation.probe();
            runOnUiThread(() -> {
                if (!started || gen != probeGeneration || activeLog != log) return;
                quick.attestation = att;
                EnvironmentProbe.evaluateFindings(quick);
                envReport = quick;
                logEnvironmentReport(activeLog, reason, quick);
                render();
                scenes.refreshProbesIfVisible();
            });
        });
    }

    private static void logEnvironmentReport(Journal targetLog, String reason, EnvironmentProbe.Report r) {
        targetLog.add("environment", "reason", reason,
                "findingCount", r.findings.size(),
                "findings", String.join(",", r.findings),
                "adbEnabled", r.settings.get("adbEnabled"),
                "adbWifiEnabled", r.settings.get("adbWifiEnabled"),
                "devSettings", r.settings.get("devSettingsEnabled"),
                "animScale", r.settings.get("animatorScale"),
                "plugged", r.battery.get("plugged"),
                "vpn", r.network.get("vpn"),
                "proxyActive", r.network.get("proxyActive"),
                "installer", r.installer.get("installer"),
                "sideloaded", r.installer.get("sideloaded"),
                "displays", r.displays.size(),
                "virtualDisplays", r.virtualDisplayCount,
                "mediaRoutePresentation", r.mediaRoute.get("presentationActive"),
                "inputDevices", r.inputDevices.size(),
                "touchDevices", r.touchDeviceCount,
                "virtualInputs", r.virtualInputCount,
                "externalInputs", r.externalInputCount,
                "declaredPressureMax", r.declaredPressureMax,
                "declaredTouchMajorMax", r.declaredTouchMajorMax,
                "uiAutomationAnomaly", r.accessibility.get("uiAutomationAnomaly"),
                "a11yGestureServices", r.accessibility.get("gestureCapableServices"),
                "a11yScreenshotServices", r.accessibility.get("screenshotCapableServices"));

        KeyAttestation.Result a = r.attestation;
        targetLog.add("attestation", "reason", reason,
                "status", a.status, "chainLength", a.chainLength,
                "attestationLevel", a.attestationLevel, "keymasterLevel", a.keymasterLevel,
                "deviceLocked", a.deviceLocked, "verifiedBootState", a.verifiedBootState,
                "osVersion", a.osVersion, "osPatchLevel", a.osPatchLevel,
                "rootSubject", a.rootSubject, "error", a.error);

        targetLog.add("privateApi", "reason", reason,
                "sysPropsStatus", r.systemProps.get("_status"),
                "roDebuggable", r.systemProps.get("ro.debuggable"),
                "roBuildTags", r.systemProps.get("ro.build.tags"),
                "bootVerifiedState", r.systemProps.get("ro.boot.verifiedbootstate"),
                "bootFlashLocked", r.systemProps.get("ro.boot.flash.locked"),
                "vbmetaState", r.systemProps.get("ro.boot.vbmeta.device_state"),
                "adbdSvc", r.systemProps.get("init.svc.adbd"),
                "usbState", r.systemProps.get("sys.usb.state"),
                "windowRootsStatus", r.windowRoots.get("status"),
                "windowRootsCount", r.windowRoots.get("count"),
                "viewRootStatus", r.viewRoot.get("status"),
                "viewRootSecure", r.viewRoot.get("secureFlag"),
                "a11yPrivateStatus", r.accessPrivate.get("status"),
                "a11yUiAutoPrivate", r.accessPrivate.get("isUiAutomationEnabled"),
                "binderStatus", r.binderServices.get("_status"),
                "binderInput", r.binderServices.get("input"),
                "binderSurfaceFlinger", r.binderServices.get("SurfaceFlinger"),
                "binderAdb", r.binderServices.get("adb"));

        targetLog.add("sandbox", "reason", reason,
                "kernelRelease", r.sandbox.get("kernelRelease"),
                "kernelKsuHint", r.sandbox.get("kernelKsuHint"),
                "tracerPid", r.sandbox.get("tracerPid"),
                "seccomp", r.sandbox.get("seccomp"),
                "selinux", r.sandbox.get("selinuxContext"),
                "debugger", r.sandbox.get("debuggerConnected"),
                "testHarness", r.sandbox.get("testHarness"),
                "mapsHits", r.sandbox.get("mapsHookHits"),
                "mapsAnonRwx", r.sandbox.get("mapsAnonRwx"),
                "mountsHits", r.sandbox.get("mountsHits"),
                "overlaySystemMounts", r.sandbox.get("overlaySystemMounts"),
                "suspiciousOverlayMounts", r.sandbox.get("suspiciousOverlayMounts"),
                "procNetTcp", r.sandbox.get("procNetTcp"),
                "pathsExists", r.sandbox.get("pathsExists"),
                "pathsEacces", r.sandbox.get("pathsEacces"),
                "stackHookHit", r.sandbox.get("stackHookHit"));

        for (Map<String, Object> d : r.displays) {
            targetLog.add("displayInfo", "reason", reason,
                    "id", d.get("id"), "name", d.get("name"), "refreshHz", d.get("refreshHz"),
                    "flags", d.get("flags"), "infoStatus", d.get("infoStatus"),
                    "type", d.get("type"), "ownerPackage", d.get("ownerPackage"));
        }
        for (Map<String, Object> dev : r.inputDevices) {
            if (Boolean.TRUE.equals(dev.get("touchscreen")) || Boolean.TRUE.equals(dev.get("virtual"))
                    || Boolean.TRUE.equals(dev.get("external"))) {
                targetLog.add("inputInfo", "reason", reason,
                        "id", dev.get("id"), "name", dev.get("name"),
                        "vendor", dev.get("vendor"), "product", dev.get("product"),
                        "virtual", dev.get("virtual"), "external", dev.get("external"),
                        "touchscreen", dev.get("touchscreen"),
                        "pressureRange", dev.get("pressureRange"),
                        "touchMajorRange", dev.get("touchMajorRange"),
                        "sizeRange", dev.get("sizeRange"));
            }
        }
    }

    private Boolean checked(int id) {
        CompoundButton button = findViewById(id);
        return button.isEnabled() ? button.isChecked() : null;
    }

    @Override protected void onStop() {
        started = false;
        probeGeneration++;
        sensors.stop();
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
        EnvironmentProbe.Report r = envReport;
        ((TextView) findViewById(R.id.riskSummary)).setText(r != null ? r.shortSummary() : "正在采样风控探针…");
        ((TextView) findViewById(R.id.imuSummary)).setText(sensors != null ? sensors.liveSummary() : "");
        ((TextView) findViewById(R.id.environment)).setText("环境 " + signals.environment);
        ((TextView) findViewById(R.id.interactions)).setText("靶面点击 " + signals.clicks
                + "   语义点击请求 " + signals.actions + "   节点构建 " + signals.nodes
                + "\n按键 " + signals.keyEvents + "   显示变化 " + signals.displayChanges
                + "   输入变化 " + signals.inputChanges);
    }
}
