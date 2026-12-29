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
import android.view.ViewGroup;
import android.widget.TextView;
import android.view.WindowManager;
import android.view.accessibility.AccessibilityNodeInfo;

import java.util.List;

import static android.os.Build.VERSION.SDK_INT;

/** Separate test APK. No persistent service, settings changes or saved screen images. */
public final class ProbeTest extends Instrumentation {
    private ObserverActivity activity;
    private final Bundle results = new Bundle();
    private UiAutomation automation;
    private boolean scenes;

    @Override public void onCreate(Bundle arguments) {
        super.onCreate(arguments);
        scenes = arguments != null && "true".equals(arguments.getString("scenes"));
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
            // Refresh environment probe while UiAutomation is active so cross-checks capture it.
            runOnMainSync(() -> activity.refreshEnvironmentProbe("probeTest"));
            boolean[] ready = new boolean[1];
            for (int i = 0; i < 20; i++) {
                runOnMainSync(() -> {
                    EnvironmentProbe.Report r = activity.envReport;
                    ready[0] = r != null && !"pending".equals(r.attestation.status);
                });
                if (ready[0]) break;
                SystemClock.sleep(150);
            }
            int[] findingCount = new int[1];
            boolean[] hasReport = new boolean[1];
            runOnMainSync(() -> {
                EnvironmentProbe.Report rep = activity.envReport;
                if (rep == null) return;
                hasReport[0] = true;
                findingCount[0] = rep.findings.size();
                results.putString("attestationStatus", rep.attestation.status);
                results.putString("deviceLocked", String.valueOf(rep.attestation.deviceLocked));
                results.putString("verifiedBootState", rep.attestation.verifiedBootState);
                results.putString("sysPropsStatus", String.valueOf(rep.systemProps.get("_status")));
                results.putString("viewRootStatus", String.valueOf(rep.viewRoot.get("status")));
                results.putBoolean("uiAutomationAnomaly", Boolean.TRUE.equals(rep.accessibility.get("uiAutomationAnomaly")));
                results.putInt("findingCount", rep.findings.size());
                results.putString("findings", String.join(",", rep.findings));
            });
            require(hasReport[0], "missing envReport");
            toggle(R.id.probes);
            expectText("1. 命中风险标签 (" + findingCount[0] + ")");
            runOnMainSync(activity.scenes::back);
            settle();
            if (scenes) exerciseScenes();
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

    private void exerciseScenes() {
        // Use actual controls and semantic actions. Keep assertions on the runner thread.
        toggle(R.id.chat);
        enter("聚焦搜索框", "黄色路牌");
        click("搜索");
        click("打开会话 · 林小满");
        expectText("周六 8:45，青石公园西门，找黄色路牌 🚲");
        enter("聚焦消息框", "模拟收到 NT147");
        click("点击发送");
        expectText("模拟收到 NT147");
        expectText("好呀，收到啦 👌");
        runOnMainSync(activity.scenes::back);
        runOnMainSync(activity.scenes::back);
        toggle(R.id.shop);
        enter("聚焦搜索框", "露营灯");
        click("搜索");
        click("查看商品 · 松塔露营灯");
        click("加入购物车");
        click("查看购物车");
        click("增加数量");
        expectText("合计  ¥178");
        click("模拟结算");
        expectText("✓  模拟下单成功\n\n2 件商品   ¥178");
        click("继续购物");
        click("查看购物车");
        expectText("购物车空空的，去逛逛");
        results.putString("scenes", "chat+cart ok");
    }

    private void enter(String tag, String text) {
        Bundle args = new Bundle();
        args.putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, text);
        perform(tag, AccessibilityNodeInfo.ACTION_SET_TEXT, args);
    }

    private void click(String tag) {
        perform(tag, AccessibilityNodeInfo.ACTION_CLICK, null);
    }

    private void perform(String tag, int action, Bundle args) {
        boolean[] handled = new boolean[1];
        runOnMainSync(() -> {
            View target = activity.scenes.findViewWithTag(tag);
            handled[0] = target != null && target.performAccessibilityAction(action, args);
        });
        require(handled[0], "action failed " + tag);
        waitForIdleSync();
    }

    private void expectText(String expected) {
        boolean[] found = new boolean[1];
        runOnMainSync(() -> found[0] = containsText(activity.scenes, expected));
        require(found[0], "missing " + expected);
    }

    private boolean containsText(View view, String expected) {
        if (view instanceof TextView text) return expected.contentEquals(text.getText());
        if (view instanceof ViewGroup group) {
            for (int i = 0; i < group.getChildCount(); i++) {
                if (containsText(group.getChildAt(i), expected)) return true;
            }
        }
        return false;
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
