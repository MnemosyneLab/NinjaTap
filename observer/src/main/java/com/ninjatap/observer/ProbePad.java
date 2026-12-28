package com.ninjatap.observer;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Path;
import android.hardware.input.InputManager;
import android.os.Bundle;
import android.util.AttributeSet;
import android.view.InputDevice;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewConfiguration;
import android.view.accessibility.AccessibilityNodeInfo;

import java.util.Locale;

import static android.os.Build.VERSION.SDK_INT;

/** The sole input surface. No activity-wide listeners, keyboard contents or device identifiers. */
public final class ProbePad extends View {
    private final ObserverActivity owner;
    private final float density;
    private final int slop;
    private final InputManager input;
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Path path = new Path();
    private Gesture.Repeats repeats;
    private Gesture gesture;
    private String device, down, tool;
    private int source;
    private int total;
    private boolean semantic, touch;
    int mark;
    String result, detail;

    public ProbePad(Context context, AttributeSet attrs) {
        super(context, attrs);
        owner = (ObserverActivity) context;
        density = getResources().getDisplayMetrics().density;
        slop = ViewConfiguration.get(owner).getScaledTouchSlop();
        input = owner.getSystemService(InputManager.class);
        setContentDescription("观测靶面");
        setFocusable(true);
        setOnClickListener(v -> {
            Signals signals = owner.signals;
            signals.clicks++;
            owner.log.add("click", "via", semantic ? "semantic" : touch ? "touch" : "other");
            owner.render();
        });
        newSeries(0);
    }

    void newSeries(int number) {
        mark = number;
        repeats = new Gesture.Repeats();
        gesture = null;
        total = 0;
        result = "在靶面点按、长按或滑动";
        detail = "只记录靶面内开始的触摸。\n系统核验通过也无法确认是真人。";
        path.reset();
        invalidate();
    }

    @Override public void onInitializeAccessibilityNodeInfo(AccessibilityNodeInfo info) {
        super.onInitializeAccessibilityNodeInfo(info);
        if (owner.signals != null) owner.signals.nodeInitialized();
    }

    @Override public boolean performAccessibilityAction(int action, Bundle args) {
        if (action != AccessibilityNodeInfo.ACTION_CLICK) return super.performAccessibilityAction(action, args);
        semantic = true;
        try {
            owner.signals.actions++;
            boolean handled = super.performAccessibilityAction(action, args);
            owner.log.add("semanticClick", "handled", handled);
            owner.render();
            return handled;
        } finally {
            semantic = false;
        }
    }

    @Override public boolean performClick() {
        return super.performClick();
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

    @Override public boolean onTouchEvent(MotionEvent e) {
        int action = e.getActionMasked();
        if (action == MotionEvent.ACTION_DOWN) {
            getParent().requestDisallowInterceptTouchEvent(true);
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
            path.reset();
            path.moveTo(e.getX(), e.getY());
        }
        Gesture g = gesture;
        if (g == null) return false;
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
            path.lineTo(g.x, g.y);
        }
        invalidate();
        if (action == MotionEvent.ACTION_UP || action == MotionEvent.ACTION_CANCEL) {
            getParent().requestDisallowInterceptTouchEvent(false);
            g.cancelled = action == MotionEvent.ACTION_CANCEL;
            g.duration = e.getEventTime() - g.start;
            gesture = null;
            if (finish(g, g.cancelled ? "n/a" : verify(e))) {
                touch = true;
                try {
                    performClick();
                } finally {
                    touch = false;
                }
            }
        }
        return true;
    }

    private boolean finish(Gesture g, String up) {
        String kind = g.kind(slop, ViewConfiguration.getLongPressTimeout());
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
        owner.render();
        return kind.equals("tap");
    }

    @Override protected void onDraw(Canvas c) {
        super.onDraw(c);
        float cx = getWidth() / 2f, cy = getHeight() / 2f;
        paint.setStyle(Paint.Style.FILL);
        paint.setColor(0xff103338);
        c.drawRoundRect(0, 0, getWidth(), getHeight(), 18 * density, 18 * density, paint);
        paint.setColor(0xff315155);
        for (float x = cx % (16 * density); x < getWidth(); x += 16 * density) {
            for (float y = cy % (16 * density); y < getHeight(); y += 16 * density) {
                c.drawCircle(x, y, density * .8f, paint);
            }
        }
        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeWidth(1.5f * density);
        paint.setColor(0xff398175);
        c.drawCircle(cx, cy, 49 * density, paint);
        paint.setColor(0xff73e7c5);
        c.drawCircle(cx, cy, 31 * density, paint);
        for (int i = 0; i < 4; i++) {
            c.drawLine(cx, cy + 42 * density, cx, cy + 56 * density, paint);
            c.rotate(90, cx, cy);
        }
        paint.setColor(0xfffaaf59);
        paint.setStrokeWidth(2.5f * density);
        c.drawPath(path, paint);
        paint.setStyle(Paint.Style.FILL);
        c.drawCircle(cx, cy, 7 * density, paint);
        paint.setTextSize(13 * density);
        paint.setColor(0xffc7f4e7);
        c.drawText("NT   /   " + String.format(Locale.ROOT, "%02d", mark), 16 * density, 26 * density, paint);
        paint.setTextAlign(Paint.Align.RIGHT);
        c.drawText("触摸试验区", getWidth() - 16 * density, getHeight() - 15 * density, paint);
        paint.setTextAlign(Paint.Align.LEFT);
    }
}
