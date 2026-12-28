package com.ninjatap.observer;

import android.accessibilityservice.AccessibilityServiceInfo;
import android.app.Activity;
import android.view.WindowManager;
import android.view.accessibility.AccessibilityManager;

import androidx.annotation.RequiresApi;

import java.util.ArrayList;
import java.util.List;
import java.util.function.Consumer;

import static android.os.Build.VERSION.SDK_INT;

/** Registrations are independent. An unavailable listener must never appear as zero events. */
final class Signals {
    private final Activity owner;
    private final Journal log;
    private final Runnable render;
    private final AccessibilityManager manager;
    private final List<Runnable> cleanup = new ArrayList<>();
    private boolean active;
    String capture = "unsupported", recording = "unsupported", services = "unsupported";
    String environment = "未知";
    int shots, changes, nodes, toolNodes, unknownNodes, actions, clicks;

    Signals(Activity owner, Journal log, Runnable render) {
        this.owner = owner;
        this.log = log;
        this.render = render;
        manager = owner.getSystemService(AccessibilityManager.class);
    }

    void start() {
        active = true;
        log.add("start", "api", SDK_INT, "density", owner.getResources().getDisplayMetrics().density,
                "slopPx", android.view.ViewConfiguration.get(owner).getScaledTouchSlop(),
                "holdMs", android.view.ViewConfiguration.getLongPressTimeout());
        if (SDK_INT >= 34) {
            try {
                registerCapture();
                capture = "listening";
            } catch (RuntimeException e) {
                capture = "error";
            }
        }
        if (SDK_INT >= 35) {
            try {
                registerRecording();
            } catch (RuntimeException e) {
                recording = "error";
            }
        }
        observeAccessibility();
        if (SDK_INT >= 33) {
            try {
                registerServices();
                services = "listening";
            } catch (RuntimeException e) {
                services = "error";
            }
        }
        log.add("registered", "capture", capture, "recordingInitial", recording, "services", services);
        snapshot("initial");
    }

    @RequiresApi(34)
    private void registerCapture() {
        Activity.ScreenCaptureCallback callback = () -> {
            if (!active) return;
            log.add("capture", "count", ++shots);
            render.run();
        };
        owner.registerScreenCaptureCallback(owner.getMainExecutor(), callback);
        cleanup.add(() -> owner.unregisterScreenCaptureCallback(callback));
    }

    @RequiresApi(35)
    private void registerRecording() {
        WindowManager window = owner.getWindowManager();
        Consumer<Integer> callback = state -> {
            if (!active) return;
            recording = stateName(state);
            log.add("recording", "state", recording, "callbacks", ++changes);
            render.run();
        };
        recording = stateName(window.addScreenRecordingCallback(owner.getMainExecutor(), callback));
        cleanup.add(() -> window.removeScreenRecordingCallback(callback));
    }

    @RequiresApi(35)
    private static String stateName(int state) {
        if (state == WindowManager.SCREEN_RECORDING_STATE_VISIBLE) return "visible";
        if (state == WindowManager.SCREEN_RECORDING_STATE_NOT_VISIBLE) return "notVisible";
        return "unknown";
    }

    private void observeAccessibility() {
        AccessibilityManager.AccessibilityStateChangeListener enabled = value -> {
            if (active) snapshot("enabledChanged");
        };
        AccessibilityManager.TouchExplorationStateChangeListener exploration = value -> {
            if (active) snapshot("explorationChanged");
        };
        try {
            manager.addAccessibilityStateChangeListener(enabled);
            cleanup.add(() -> manager.removeAccessibilityStateChangeListener(enabled));
            manager.addTouchExplorationStateChangeListener(exploration);
            cleanup.add(() -> manager.removeTouchExplorationStateChangeListener(exploration));
        } catch (RuntimeException e) {
            log.add("accessibilityListenerError", "type", e.getClass().getSimpleName());
        }
    }

    @RequiresApi(33)
    private void registerServices() {
        AccessibilityManager.AccessibilityServicesStateChangeListener callback = ignored -> {
            if (active) snapshot("servicesChanged");
        };
        manager.addAccessibilityServicesStateChangeListener(owner.getMainExecutor(), callback);
        cleanup.add(() -> manager.removeAccessibilityServicesStateChangeListener(callback));
    }

    void snapshot(String reason) {
        try {
            boolean enabled = manager.isEnabled();
            boolean exploration = manager.isTouchExplorationEnabled();
            int count = manager.getEnabledAccessibilityServiceList(AccessibilityServiceInfo.FEEDBACK_ALL_MASK).size();
            environment = (enabled ? "开" : "关") + "   服务 " + count + "   触摸探索 " + (exploration ? "开" : "关");
            log.add("accessibility", "reason", reason, "enabled", enabled,
                    "serviceCount", count, "exploration", exploration);
        } catch (RuntimeException e) {
            environment = "读取失败";
            log.add("accessibility", "reason", reason, "status", "error");
        }
        render.run();
    }

    // Never call this API from a click handler or poll it as an environment flag.
    // Do not invalidate the view here: an accessibility client can re-query after updates.
    void nodeInitialized() {
        if (!active) return;
        nodes++;
        if (SDK_INT < 34) {
            unknownNodes++;
            return;
        }
        try {
            if (manager.isRequestFromAccessibilityTool()) toolNodes++;
        } catch (RuntimeException e) {
            unknownNodes++;
        }
    }

    void checkpoint(String type, int mark) {
        log.add(type, "mark", mark, "captureCallbacks", capture.equals("listening") ? shots : null,
                "recording", recording, "recordingCallbacks", recordingListening() ? changes : null,
                "nodeInitializations", nodes, "toolTrue", SDK_INT >= 34 ? toolNodes : null,
                "toolUnknown", unknownNodes, "semanticClicks", actions, "clicks", clicks);
    }

    boolean recordingListening() {
        return SDK_INT >= 35 && !recording.equals("error");
    }

    void stop(int mark) {
        active = false;
        checkpoint("stop", mark);
        for (Runnable remove : cleanup) {
            try {
                remove.run();
            } catch (RuntimeException e) {
                log.add("unregisterError", "type", e.getClass().getSimpleName());
            }
        }
    }
}
