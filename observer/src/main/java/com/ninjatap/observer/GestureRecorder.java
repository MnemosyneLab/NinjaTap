package com.ninjatap.observer;

import android.hardware.input.InputManager;
import android.os.SystemClock;
import android.view.InputDevice;
import android.view.MotionEvent;
import android.view.VerifiedInputEvent;
import android.view.VerifiedMotionEvent;
import android.view.ViewConfiguration;

import java.util.List;
import java.util.Locale;

import static android.os.Build.VERSION.SDK_INT;

/** Observe the original dispatch stream without retaining events or consuming them. */
final class GestureRecorder {
    private static final int FLAG_IS_GENERATED_GESTURE = 0x8;
    private static final int FLAG_TAINTED = 0x80000000;

    private final ObserverActivity owner;
    private final int slop;
    private final float density;
    private final InputManager input;
    private final Gesture.Repeats repeats = new Gesture.Repeats();
    private Gesture gesture;
    private String device, deviceName, down, tool;
    private int source, deviceId;
    private long firstDownTime, downElapsedNs, lastUpTime = -1L, interGapMs = -1L;
    private long lagDownMs;
    private boolean downTimeMismatch, verifiedMismatch, tainted;
    private Integer eventDisplayId;
    int total;
    String kind, result, detail;

    GestureRecorder(ObserverActivity owner) {
        this.owner = owner;
        density = owner.getResources().getDisplayMetrics().density;
        slop = ViewConfiguration.get(owner).getScaledTouchSlop();
        input = owner.getSystemService(InputManager.class);
    }

    private String verify(MotionEvent e) {
        if (SDK_INT < 30) return "unsupported";
        try {
            VerifiedInputEvent v = input.verifyInputEvent(e);
            if (v == null) return "unverified";
            if (v instanceof VerifiedMotionEvent vme) {
                if (vme.getDeviceId() != e.getDeviceId()
                        || vme.getActionMasked() != e.getActionMasked()
                        || Math.abs(vme.getEventTimeNanos() / 1_000_000L - e.getEventTime()) > 2
                        || Math.hypot(vme.getRawX() - e.getRawX(), vme.getRawY() - e.getRawY()) > 1.5) {
                    verifiedMismatch = true;
                }
            }
            return "verified";
        } catch (RuntimeException ex) {
            return "error";
        }
    }

    private static String deviceType(InputDevice device) {
        if (device == null) return "unknown";
        if (device.isVirtual()) return "virtual";
        if (SDK_INT < 29) return "nonVirtual";
        return device.isExternal() ? "external" : "internal";
    }

    Gesture accept(MotionEvent e, int mark) {
        int action = e.getActionMasked();
        if (action == MotionEvent.ACTION_DOWN) {
            gesture = new Gesture(e.getEventTime(), e.getPointerId(0), e.getX(), e.getY());
            InputDevice dev = e.getDevice();
            device = deviceType(dev);
            deviceName = dev != null ? dev.getName() : "none";
            deviceId = e.getDeviceId();
            tool = switch (e.getToolType(0)) {
                case MotionEvent.TOOL_TYPE_FINGER -> "finger";
                case MotionEvent.TOOL_TYPE_STYLUS -> "stylus";
                case MotionEvent.TOOL_TYPE_MOUSE -> "mouse";
                case MotionEvent.TOOL_TYPE_ERASER -> "eraser";
                case MotionEvent.TOOL_TYPE_UNKNOWN -> "unknown";
                default -> "other";
            };
            source = e.getSource();
            firstDownTime = e.getDownTime();
            downElapsedNs = SystemClock.elapsedRealtimeNanos();
            lagDownMs = SystemClock.uptimeMillis() - e.getEventTime();
            interGapMs = lastUpTime >= 0 ? e.getEventTime() - lastUpTime : -1L;
            downTimeMismatch = false;
            verifiedMismatch = false;
            Boolean t = PrivateProbe.motionIsTainted(e);
            tainted = Boolean.TRUE.equals(t) || (e.getFlags() & FLAG_TAINTED) != 0;
            eventDisplayId = PrivateProbe.motionDisplayId(e);
            down = verify(e);
        }
        Gesture g = gesture;
        if (g == null) return null;
        if (e.getDownTime() != firstDownTime) downTimeMismatch = true;
        g.flags |= e.getFlags();
        g.pointers = Math.max(g.pointers, e.getPointerCount());
        if (e.getPointerCount() == 2) {
            g.span((float) Math.hypot(e.getX(0) - e.getX(1), e.getY(0) - e.getY(1)));
        }
        int i = e.findPointerIndex(g.pointer);
        if (i >= 0) {
            g.history += e.getHistorySize();
            for (int h = 0; h < e.getHistorySize(); h++) {
                g.sample(e.getHistoricalEventTime(h),
                        e.getHistoricalX(i, h), e.getHistoricalY(i, h),
                        e.getHistoricalPressure(i, h), e.getHistoricalSize(i, h),
                        e.getHistoricalTouchMajor(i, h), e.getHistoricalTouchMinor(i, h),
                        e.getHistoricalToolMajor(i, h), e.getHistoricalOrientation(i, h));
            }
            g.sample(e.getEventTime(),
                    e.getX(i), e.getY(i), e.getPressure(i), e.getSize(i),
                    e.getTouchMajor(i), e.getTouchMinor(i),
                    e.getToolMajor(i), e.getOrientation(i));
        }
        if (action == MotionEvent.ACTION_UP || action == MotionEvent.ACTION_CANCEL) {
            g.cancelled = action == MotionEvent.ACTION_CANCEL;
            g.duration = e.getEventTime() - g.start;
            long upElapsedNs = SystemClock.elapsedRealtimeNanos();
            long lagUpMs = SystemClock.uptimeMillis() - e.getEventTime();
            lastUpTime = e.getEventTime();
            gesture = null;
            finish(g, mark, g.cancelled ? "n/a" : verify(e), upElapsedNs, lagUpMs);
        }
        return g;
    }

    private void finish(Gesture g, int mark, String up, long upElapsedNs, long lagUpMs) {
        kind = g.kind(slop, ViewConfiguration.getLongPressTimeout());
        String axes = g.axes(density);
        int streak = repeats.accept(g, kind);
        boolean covered = (g.flags & MotionEvent.FLAG_WINDOW_IS_OBSCURED) != 0;
        Boolean partial = SDK_INT < 29 ? null : (g.flags & MotionEvent.FLAG_WINDOW_IS_PARTIALLY_OBSCURED) != 0;
        boolean generatedFlag = (g.flags & FLAG_IS_GENERATED_GESTURE) != 0;

        SensorMonitor.Correlation imu = owner.sensors != null
                ? owner.sensors.correlate(downElapsedNs, upElapsedNs)
                : new SensorMonitor.Correlation("n/a", 0, 0f, 0f, 0f, 0f, -1);

        List<String> anomalyList = g.anomalies(kind, axes, device, deviceId, tool, down, up,
                covered, partial, streak, imu.state, interGapMs, verifiedMismatch, tainted, generatedFlag);
        String anomalies = String.join(",", anomalyList);

        owner.log.add("gesture", "mark", mark, "index", ++total, "kind", kind,
                "source", source, "device", device, "deviceId", deviceId, "deviceName", deviceName,
                "tool", tool, "down", down, "up", up, "verifiedMismatch", verifiedMismatch,
                "covered", covered, "partial", partial, "rawFlags", g.flags,
                "displayId", eventDisplayId, "downTimeMismatch", downTimeMismatch,
                "durationMs", g.duration, "interGapMs", interGapMs,
                "lagDownMs", lagDownMs, "lagUpMs", lagUpMs,
                "pointers", g.pointers, "spanStart", g.firstSpan, "spanEnd", g.lastSpan,
                "samples", g.samples, "history", g.history,
                "x0", g.x0, "y0", g.y0, "x1", g.x, "y1", g.y,
                "pathPx", Math.round(g.path), "straightness", g.straightness(),
                "maxDevPx", g.maxDeviationPx(), "subpixelRatio", g.subpixelRatio(),
                "dtMeanMs", g.dtMeanMs(), "dtStdMs", g.dtStdMs(), "dtZero", g.dtZeroCount,
                "peakVelPxS", Math.round(g.peakVelPxS), "endVelPxS", Math.round(g.endVelPxS),
                "pressureMin", g.minPressure, "pressureMax", g.maxPressure, "pressureCurve", g.pressureCurve(),
                "sizeMin", g.minSize, "sizeMax", g.maxSize,
                "touchMajorMin", g.minTouchMajor, "touchMajorMax", g.maxTouchMajor,
                "touchMinorMin", g.minTouchMinor, "touchMinorMax", g.maxTouchMinor,
                "orientMin", g.minOrient, "orientMax", g.maxOrient,
                "axes", axes, "samePointTaps", streak,
                "imuState", imu.state, "imuSamples", imu.samples,
                "accelPeak", imu.accelPeak, "accelBase", imu.accelBaseline,
                "gyroPeak", imu.gyroPeak, "gyroBase", imu.gyroBaseline,
                "tiltDeg", imu.tiltDeg, "anomalies", anomalies);

        String label = switch (kind) {
            case "tap" -> "点按";
            case "move" -> "滑动";
            case "hold" -> "长按";
            case "multi" -> "多指";
            default -> "已取消";
        };
        String note = anomalyList.isEmpty() ? "" : String.join(" · ", anomalyList);
        result = label + "   " + g.duration + " ms   " + g.samples + " 样本" + (note.isEmpty() ? "" : "   " + note);
        String distance = g.pointers == 2 && g.firstSpan != null
                ? "间距 " + Math.round(g.firstSpan) + " → " + Math.round(g.lastSpan)
                : String.format(Locale.ROOT, "路径 %d (偏离 %.1f)", Math.round(g.path), g.maxDeviationPx());
        detail = String.format(Locale.ROOT,
                "压力 %.2f–%.2f (%s)    %s px    %d 指\n"
                        + "设备 %s (#%d)   工具 %s   亚像素 %.0f%%\n"
                        + "核验 ↓ %s   ↑ %s   IMU %s (陀螺 %.4f · 倾角 %d°)",
                g.minPressure, g.maxPressure, g.pressureCurve(), distance, g.pointers,
                device, deviceId, tool, g.subpixelRatio() * 100f,
                down, up, imu.state, imu.gyroPeak, imu.tiltDeg);
    }
}
