package com.ninjatap.observer;

import android.accessibilityservice.AccessibilityServiceInfo;
import android.app.Activity;
import android.hardware.display.DisplayManager;
import android.hardware.input.InputManager;
import android.os.Handler;
import android.os.Looper;
import android.view.Choreographer;
import android.view.Display;
import android.view.InputDevice;
import android.view.KeyEvent;
import android.view.WindowManager;
import android.view.accessibility.AccessibilityManager;

import androidx.annotation.RequiresApi;

import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.function.Consumer;

import static android.os.Build.VERSION.SDK_INT;

/** Registrations are independent. An unavailable listener must never appear as zero events. */
final class Signals {
    private final Activity owner;
    private final Journal log;
    private final Runnable render;
    private final AccessibilityManager manager;
    private final DisplayManager displayManager;
    private final InputManager inputManager;
    private final List<Runnable> cleanup = new ArrayList<>();
    private final Handler mainHandler = new Handler(Looper.getMainLooper());
    private boolean active;
    String capture = "unsupported", recording = "unsupported", services = "unsupported";
    String displayListen = "unsupported", inputListen = "unsupported";
    String environment = "未知";
    int shots, changes, nodes, toolNodes, unknownNodes, actions, clicks;
    int displayChanges, inputChanges, keyEvents, focusChanges, filteredTouches;
    int frameCount, jankFrames;
    long lastFrameNs;
    double frameSumMs;
    double targetFrameMs = 16.67;

    private final Choreographer.FrameCallback frameCallback = new Choreographer.FrameCallback() {
        @Override public void doFrame(long frameTimeNanos) {
            if (!active) return;
            if (lastFrameNs != 0) {
                double dtMs = (frameTimeNanos - lastFrameNs) / 1_000_000.0;
                if (dtMs > 0 && dtMs < 500.0) {
                    frameCount++;
                    frameSumMs += dtMs;
                    if (dtMs > Math.max(targetFrameMs, 16.67) * 1.8) jankFrames++;
                }
            }
            lastFrameNs = frameTimeNanos;
            Choreographer.getInstance().postFrameCallback(this);
        }
    };

    Signals(Activity owner, Journal log, Runnable render) {
        this.owner = owner;
        this.log = log;
        this.render = render;
        manager = owner.getSystemService(AccessibilityManager.class);
        displayManager = owner.getSystemService(DisplayManager.class);
        inputManager = owner.getSystemService(InputManager.class);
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
        observeDisplays();
        observeInputDevices();
        startChoreographer();
        log.add("registered", "capture", capture, "recordingInitial", recording, "services", services,
                "displayListener", displayListen, "inputListener", inputListen);
        snapshot("initial");
    }

    private void startChoreographer() {
        try {
            Display d = displayManager != null ? displayManager.getDisplay(Display.DEFAULT_DISPLAY) : null;
            float hz = d != null ? d.getRefreshRate() : 60f;
            targetFrameMs = hz > 10f ? 1000.0 / hz : 16.67;
            lastFrameNs = 0;
            Choreographer.getInstance().postFrameCallback(frameCallback);
            cleanup.add(() -> Choreographer.getInstance().removeFrameCallback(frameCallback));
        } catch (RuntimeException ignored) {
        }
    }

    private void observeDisplays() {
        if (displayManager == null) return;
        try {
            DisplayManager.DisplayListener listener = new DisplayManager.DisplayListener() {
                @Override public void onDisplayAdded(int displayId) { logDisplay("added", displayId); }
                @Override public void onDisplayRemoved(int displayId) { logDisplay("removed", displayId); }
                @Override public void onDisplayChanged(int displayId) { logDisplay("changed", displayId); }
            };
            displayManager.registerDisplayListener(listener, mainHandler);
            cleanup.add(() -> displayManager.unregisterDisplayListener(listener));
            displayListen = "listening";
        } catch (RuntimeException e) {
            displayListen = "error";
        }
    }

    private void logDisplay(String op, int displayId) {
        if (!active) return;
        displayChanges++;
        Display d = displayManager.getDisplay(displayId);
        if (d != null && displayId == Display.DEFAULT_DISPLAY) {
            float hz = d.getRefreshRate();
            if (hz > 10f) targetFrameMs = 1000.0 / hz;
        }
        String name = d != null ? d.getName() : "removed";
        Object ownerPkg = null;
        Object type = null;
        if (d != null) {
            Map<String, Object> info = PrivateProbe.displayInfo(d);
            ownerPkg = info.get("ownerPackage");
            type = info.get("type");
        }
        log.add("displayChange", "op", op, "displayId", displayId, "name", name,
                "type", type, "ownerPackage", ownerPkg);
        render.run();
    }

    private void observeInputDevices() {
        if (inputManager == null) return;
        try {
            InputManager.InputDeviceListener listener = new InputManager.InputDeviceListener() {
                @Override public void onInputDeviceAdded(int deviceId) { logInputDevice("added", deviceId); }
                @Override public void onInputDeviceRemoved(int deviceId) { logInputDevice("removed", deviceId); }
                @Override public void onInputDeviceChanged(int deviceId) { logInputDevice("changed", deviceId); }
            };
            inputManager.registerInputDeviceListener(listener, mainHandler);
            cleanup.add(() -> inputManager.unregisterInputDeviceListener(listener));
            inputListen = "listening";
        } catch (RuntimeException e) {
            inputListen = "error";
        }
    }

    private void logInputDevice(String op, int deviceId) {
        if (!active) return;
        inputChanges++;
        InputDevice dev = inputManager.getInputDevice(deviceId);
        log.add("inputDeviceChange", "op", op, "deviceId", deviceId,
                "name", dev != null ? dev.getName() : "removed",
                "virtual", dev != null && dev.isVirtual(),
                "external", dev != null && SDK_INT >= 29 && dev.isExternal());
        render.run();
    }

    void recordKeyEvent(KeyEvent event) {
        if (!active || event == null || event.getAction() != KeyEvent.ACTION_DOWN) return;
        keyEvents++;
        InputDevice dev = event.getDevice();
        String verified = "unsupported";
        if (SDK_INT >= 30 && inputManager != null) {
            try {
                verified = inputManager.verifyInputEvent(event) == null ? "unverified" : "verified";
            } catch (RuntimeException e) {
                verified = "error";
            }
        }
        log.add("keyEvent", "keyCode", KeyEvent.keyCodeToString(event.getKeyCode()),
                "deviceId", event.getDeviceId(),
                "device", dev == null ? "unknown" : dev.isVirtual() ? "virtual"
                        : (SDK_INT >= 29 && dev.isExternal() ? "external" : "internal"),
                "flags", event.getFlags(), "verified", verified);
    }

    void recordFocusChange(boolean hasFocus) {
        if (!active) return;
        focusChanges++;
        log.add("focus", "hasFocus", hasFocus);
    }

    void recordSecurityFilter(int flags) {
        if (!active) return;
        filteredTouches++;
        log.add("securityFilter", "flags", flags);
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
            boolean uiAutoAnomaly = enabled && count == 0;
            environment = (enabled ? "开" : "关") + "   服务 " + count + "   触摸探索 " + (exploration ? "开" : "关")
                    + (uiAutoAnomaly ? "   [无服务开启异常]" : "");
            log.add("accessibility", "reason", reason, "enabled", enabled,
                    "serviceCount", count, "exploration", exploration,
                    "uiAutomationAnomaly", uiAutoAnomaly);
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

    double avgFrameMs() {
        return frameCount == 0 ? 0.0 : Math.round(frameSumMs / frameCount * 100.0) / 100.0;
    }

    void checkpoint(String type, int mark) {
        log.add(type, "mark", mark, "captureCallbacks", capture.equals("listening") ? shots : null,
                "recording", recording, "recordingCallbacks", recordingListening() ? changes : null,
                "nodeInitializations", nodes, "toolTrue", SDK_INT >= 34 ? toolNodes : null,
                "toolUnknown", unknownNodes, "semanticClicks", actions, "clicks", clicks,
                "displayChanges", displayChanges, "inputChanges", inputChanges,
                "keyEvents", keyEvents, "focusChanges", focusChanges,
                "filteredTouches", filteredTouches,
                "frames", frameCount, "jankFrames", jankFrames, "avgFrameMs", avgFrameMs());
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
