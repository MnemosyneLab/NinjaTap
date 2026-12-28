package com.ninjatap.observer;

import android.app.Activity;
import android.app.Instrumentation;
import android.app.UiAutomation;
import android.content.Intent;
import android.graphics.Bitmap;
import android.graphics.Color;
import android.os.Bundle;
import android.os.SystemClock;
import android.view.View;
import android.view.WindowManager;
import android.view.accessibility.AccessibilityNodeInfo;

import java.util.List;

import static android.os.Build.VERSION.SDK_INT;

/** Separate test APK. No persistent service, settings changes or saved screen images. */
public final class ProbeTest extends Instrumentation {
    private ObserverActivity activity;
    private final Bundle results = new Bundle();
    private UiAutomation automation;

    @Override public void onCreate(Bundle arguments) {
        super.onCreate(arguments);
        start();
    }

    @Override public void onStart() {
        int code = Activity.RESULT_CANCELED;
        try {
            activity = (ObserverActivity) startActivitySync(new Intent(getTargetContext(), ObserverActivity.class)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK));
            settle();
            automation = getUiAutomation(UiAutomation.FLAG_DONT_SUPPRESS_ACCESSIBILITY_SERVICES);
            settle();
            AccessibilityNodeInfo target = findPad();
            require(target != null, "missing target");
            require(target.performAction(AccessibilityNodeInfo.ACTION_CLICK), "action rejected");
            settle();
            runOnMainSync(() -> {
                Signals s = activity.signals;
                results.putInt("semanticRequests", s.actions);
                results.putInt("clicks", s.clicks);
                results.putInt("nodeInitializations", s.nodes);
            });
            require(results.getInt("semanticRequests") == 1 && results.getInt("clicks") == 1
                    && results.getInt("nodeInitializations") > 0, "semantic path");
            // A click without touch can also be a local call, without a semantic request.
            runOnMainSync(() -> activity.findViewById(R.id.pad).performClick());
            settle();
            require(activity.signals.clicks == 2 && activity.signals.actions == 1, "local click path");
            if (SDK_INT >= 34) {
                toggle(R.id.accessSensitive);
                require(activity.findViewById(R.id.pad).isAccessibilityDataSensitive(), "sensitive flag");
                require(automation.clearCache(), "cannot refresh node cache");
                results.putBoolean("sensitiveNodeFound", findPad() != null);
                toggle(R.id.accessSensitive);
            }
            if (SDK_INT >= 31) {
                toggle(R.id.overlay);
                toggle(R.id.overlay);
            }
            if (SDK_INT >= 35) {
                toggle(R.id.contentSensitive);
                require(activity.findViewById(R.id.pad).isContentSensitive(), "content sensitivity");
                results.putString("sensitiveMarker", marker());
                toggle(R.id.contentSensitive);
            }
            String control = marker();
            results.putString("plainMarker", control);
            require(control.equals("present"), "marker control");
            toggle(R.id.secure);
            require((activity.getWindow().getAttributes().flags & WindowManager.LayoutParams.FLAG_SECURE) != 0,
                    "window flag");
            results.putString("secureMarker", marker());
            toggle(R.id.secure);
            results.putString("restoredMarker", marker());
            require("present".equals(results.getString("restoredMarker")), "restored marker control");
            runOnMainSync(() -> activity.findViewById(R.id.mark).performClick());
            settle();
            code = Activity.RESULT_OK;
        } catch (Throwable failure) {
            results.putString("failure", failure instanceof AssertionError
                    ? failure.getMessage() : failure.getClass().getSimpleName());
        } finally {
            if (activity != null) runOnMainSync(activity::finish);
            waitForIdleSync();
            SystemClock.sleep(400);
            finish(code, results);
        }
    }

    private void toggle(int id) {
        runOnMainSync(() -> activity.findViewById(id).performClick());
        settle();
    }

    private void settle() {
        waitForIdleSync();
        SystemClock.sleep(500);
        require(activity.hasWindowFocus(), "observer lost focus");
    }

    private AccessibilityNodeInfo findPad() {
        require(activity.hasWindowFocus(), "not focused");
        AccessibilityNodeInfo root = automation.getRootInActiveWindow();
        require(root != null && getTargetContext().getPackageName().contentEquals(root.getPackageName()),
                "wrong window");
        List<AccessibilityNodeInfo> nodes = root.findAccessibilityNodeInfosByText("观测靶面");
        return nodes.isEmpty() ? null : nodes.get(0);
    }

    private String marker() {
        int[] xy = new int[2];
        runOnMainSync(() -> {
            View pad = activity.findViewById(R.id.pad);
            pad.getLocationOnScreen(xy);
            xy[0] += pad.getWidth() / 2;
            xy[1] += pad.getHeight() / 2;
        });
        require(activity.hasWindowFocus(), "not focused");
        Bitmap bitmap = automation.takeScreenshot();
        if (bitmap == null) return "noImage";
        try {
            int pixel = bitmap.getPixel(xy[0], xy[1]);
            return Math.abs(Color.red(pixel) - 250) < 15 && Math.abs(Color.green(pixel) - 175) < 15
                    && Math.abs(Color.blue(pixel) - 89) < 15 ? "present" : "absent";
        } finally {
            bitmap.recycle();
        }
    }

    private static void require(boolean condition, String label) {
        if (!condition) throw new AssertionError(label);
    }
}
