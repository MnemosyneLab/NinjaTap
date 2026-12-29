package com.ninjatap.observer;

import android.hardware.input.InputManager;
import android.view.InputDevice;
import android.view.MotionEvent;
import android.view.ViewConfiguration;

import java.util.Locale;

import static android.os.Build.VERSION.SDK_INT;

/** Observe the original dispatch stream without retaining events or consuming them. */
final class GestureRecorder {
    private final ObserverActivity owner;
    private final int slop;
    private final float density;
    private final InputManager input;
    private final Gesture.Repeats repeats = new Gesture.Repeats();
    private Gesture gesture;
    private String device, down, tool;
    private int source;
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
            return input.verifyInputEvent(e) == null ? "unverified" : "verified";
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
            device = deviceType(e.getDevice());
            tool = switch (e.getToolType(0)) {
                case MotionEvent.TOOL_TYPE_FINGER -> "finger";
                case MotionEvent.TOOL_TYPE_STYLUS -> "stylus";
                case MotionEvent.TOOL_TYPE_MOUSE -> "mouse";
                case MotionEvent.TOOL_TYPE_ERASER -> "eraser";
                case MotionEvent.TOOL_TYPE_UNKNOWN -> "unknown";
                default -> "other";
            };
            source = e.getSource();
            down = verify(e);
        }
        Gesture g = gesture;
        if (g == null) return null;
        g.flags |= e.getFlags();
        g.pointers = Math.max(g.pointers, e.getPointerCount());
        if (e.getPointerCount() == 2) {
            g.span((float) Math.hypot(e.getX(0) - e.getX(1), e.getY(0) - e.getY(1)));
        }
        int i = e.findPointerIndex(g.pointer);
        if (i >= 0) {
            g.history += e.getHistorySize();
            for (int h = 0; h < e.getHistorySize(); h++) {
                g.sample(e.getHistoricalX(i, h), e.getHistoricalY(i, h),
                        e.getHistoricalPressure(i, h), e.getHistoricalSize(i, h));
            }
            g.sample(e.getX(i), e.getY(i), e.getPressure(i), e.getSize(i));
        }
        if (action == MotionEvent.ACTION_UP || action == MotionEvent.ACTION_CANCEL) {
            g.cancelled = action == MotionEvent.ACTION_CANCEL;
            g.duration = e.getEventTime() - g.start;
            gesture = null;
            finish(g, mark, g.cancelled ? "n/a" : verify(e));
        }
        return g;
    }

    private void finish(Gesture g, int mark, String up) {
        kind = g.kind(slop, ViewConfiguration.getLongPressTimeout());
        String axes = g.axes(density);
        int streak = repeats.accept(g, kind);
        boolean covered = (g.flags & MotionEvent.FLAG_WINDOW_IS_OBSCURED) != 0;
        Boolean partial = SDK_INT < 29 ? null : (g.flags & MotionEvent.FLAG_WINDOW_IS_PARTIALLY_OBSCURED) != 0;
        owner.log.add("gesture", "mark", mark, "index", ++total, "kind", kind,
                "source", source, "device", device, "tool", tool, "down", down, "up", up,
                "covered", covered, "partial", partial, "durationMs", g.duration, "pointers", g.pointers,
                "spanStart", g.firstSpan, "spanEnd", g.lastSpan,
                "samples", g.samples, "history", g.history, "x0", g.x0, "y0", g.y0, "x1", g.x, "y1", g.y,
                "pathPx", Math.round(g.path), "pressureMin", g.minPressure, "pressureMax", g.maxPressure,
                "sizeMin", g.minSize, "sizeMax", g.maxSize, "axes", axes, "samePointTaps", streak);
        String label = switch (kind) {
            case "tap" -> "点按";
            case "move" -> "滑动";
            case "hold" -> "长按";
            case "multi" -> "多指";
            default -> "已取消";
        };
        String note = covered || Boolean.TRUE.equals(partial) ? "遮挡标记"
                : streak >= 4 ? "同点连击 × " + streak : axes.equals("constant") ? "恒定接触轴" : "";
        result = label + "   " + g.duration + " ms   " + g.samples + " 样本   " + note;
        String distance = g.pointers == 2 && g.firstSpan != null
                ? "间距 " + Math.round(g.firstSpan) + " → " + Math.round(g.lastSpan)
                : "路径 " + Math.round(g.path);
        detail = String.format(Locale.ROOT, "压力 %.2f–%.2f    %s px    %d 指\n设备 %s   工具 %s\n核验 ↓ %s   ↑ %s",
                g.minPressure, g.maxPressure, distance, g.pointers, device, tool, down, up);
    }
}
