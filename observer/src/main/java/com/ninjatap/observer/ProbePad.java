package com.ninjatap.observer;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Path;
import android.os.Bundle;
import android.util.AttributeSet;
import android.view.MotionEvent;
import android.view.View;
import android.view.accessibility.AccessibilityNodeInfo;

import java.util.Locale;

/** Dedicated gesture test surface. No activity-wide listeners, keyboard contents or device identifiers. */
public final class ProbePad extends View {
    private final ObserverActivity owner;
    private final float density;
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Path path = new Path();
    private GestureRecorder recorder;
    private boolean semantic, touch;
    int mark;
    String result, detail;

    public ProbePad(Context context, AttributeSet attrs) {
        super(context, attrs);
        owner = (ObserverActivity) context;
        density = getResources().getDisplayMetrics().density;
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
        recorder = new GestureRecorder(owner);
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

    @Override public boolean onFilterTouchEventForSecurity(MotionEvent event) {
        int flags = event.getFlags();
        if ((flags & MotionEvent.FLAG_WINDOW_IS_OBSCURED) != 0
                || (android.os.Build.VERSION.SDK_INT >= 29
                && (flags & MotionEvent.FLAG_WINDOW_IS_PARTIALLY_OBSCURED) != 0)) {
            if (owner.signals != null) owner.signals.recordSecurityFilter(flags);
        }
        return super.onFilterTouchEventForSecurity(event);
    }

    @Override public boolean onTouchEvent(MotionEvent e) {
        int action = e.getActionMasked();
        Gesture g = recorder.accept(e, mark);
        if (g == null) return false;
        if (action == MotionEvent.ACTION_DOWN) {
            getParent().requestDisallowInterceptTouchEvent(true);
            path.reset();
            path.moveTo(g.x, g.y);
        }
        path.lineTo(g.x, g.y);
        invalidate();
        if (action == MotionEvent.ACTION_UP || action == MotionEvent.ACTION_CANCEL) {
            getParent().requestDisallowInterceptTouchEvent(false);
            result = recorder.result;
            detail = recorder.detail;
            owner.render();
            if (recorder.kind.equals("tap")) {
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
