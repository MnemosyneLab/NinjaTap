package com.ninjatap.observer;

import android.accessibilityservice.AccessibilityServiceInfo;
import android.content.ContentResolver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.ApplicationInfo;
import android.content.pm.InstallSourceInfo;
import android.hardware.display.DisplayManager;
import android.hardware.input.InputManager;
import android.media.MediaRouter;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.net.ProxyInfo;
import android.os.BatteryManager;
import android.provider.Settings;
import android.view.Display;
import android.view.InputDevice;
import android.view.MotionEvent;
import android.view.View;
import android.view.accessibility.AccessibilityManager;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;

import static android.os.Build.VERSION.SDK_INT;

/**
 * Comprehensive non-root, non-exploit risk-control environment audit.
 * Combines public Android APIs, Settings cross-checks, Display/InputDevice inventories,
 * Hardware Key Attestation, and PrivateProbe reflection/sandbox signals.
 */
final class EnvironmentProbe {

    static final class Report {
        final List<String> findings = new ArrayList<>();
        final Map<String, Object> settings = new LinkedHashMap<>();
        final Map<String, Object> accessibility = new LinkedHashMap<>();
        final Map<String, Object> battery = new LinkedHashMap<>();
        final Map<String, Object> network = new LinkedHashMap<>();
        final Map<String, Object> installer = new LinkedHashMap<>();
        final List<Map<String, Object>> displays = new ArrayList<>();
        final Map<String, Object> mediaRoute = new LinkedHashMap<>();
        final List<Map<String, Object>> inputDevices = new ArrayList<>();
        final Map<String, String> systemProps = new LinkedHashMap<>();
        final Map<String, Object> sandbox = new LinkedHashMap<>();
        final Map<String, Object> windowRoots = new LinkedHashMap<>();
        final Map<String, Object> viewRoot = new LinkedHashMap<>();
        final Map<String, Object> accessPrivate = new LinkedHashMap<>();
        final Map<String, String> binderServices = new LinkedHashMap<>();
        KeyAttestation.Result attestation = new KeyAttestation.Result();
        int touchDeviceCount, virtualInputCount, externalInputCount, virtualDisplayCount;
        float declaredPressureMax = -1f;
        float declaredTouchMajorMax = -1f;

        String shortSummary() {
            String boot = attestation.deviceLocked == null ? "证明:" + attestation.status
                    : (attestation.deviceLocked ? "BL锁" : "BL解锁") + "/" + attestation.verifiedBootState;
            String adb = Integer.valueOf(1).equals(settings.get("adbEnabled")) ? "ADB开" : "ADB关";
            String usb = String.valueOf(battery.getOrDefault("plugged", "none"));
            return "风险 " + findings.size() + " · " + boot + " · " + adb + " · 供电:" + usb
                    + "\n显示 " + displays.size() + " (虚拟 " + virtualDisplayCount
                    + ") · 输入 " + inputDevices.size() + " (额外虚拟 " + virtualInputCount + ")";
        }
    }

    static Report collect(Context context, View rootView, boolean includeAttestation) {
        Report r = new Report();
        collectSettings(context, r);
        collectAccessibility(context, r);
        collectBattery(context, r);
        collectNetwork(context, r);
        collectInstaller(context, r);
        collectDisplays(context, r);
        collectInputDevices(context, r);
        r.systemProps.putAll(PrivateProbe.systemProperties());
        r.sandbox.putAll(PrivateProbe.sandboxAudit());
        r.windowRoots.putAll(PrivateProbe.windowManagerRoots());
        r.viewRoot.putAll(PrivateProbe.viewRootFlags(rootView));
        r.accessPrivate.putAll(PrivateProbe.accessibilityPrivate(
                context.getSystemService(AccessibilityManager.class)));
        r.binderServices.putAll(PrivateProbe.binderServices());
        if (includeAttestation) {
            r.attestation = KeyAttestation.probe();
        } else {
            r.attestation.status = "pending";
        }
        evaluateFindings(r);
        return r;
    }

    static void evaluateFindings(Report r) {
        r.findings.clear();
        if (Boolean.FALSE.equals(r.attestation.deviceLocked)) r.findings.add("tee_bootloader_unlocked");
        if ("unverified".equals(r.attestation.verifiedBootState)
                || "selfSigned".equals(r.attestation.verifiedBootState)
                || "failed".equals(r.attestation.verifiedBootState)) {
            r.findings.add("tee_boot_" + r.attestation.verifiedBootState);
        }
        String vb = r.systemProps.get("ro.boot.verifiedbootstate");
        if (vb != null && !vb.isEmpty() && !"green".equalsIgnoreCase(vb)) {
            r.findings.add("prop_boot_" + vb.toLowerCase(Locale.ROOT));
        }
        if ("0".equals(r.systemProps.get("ro.boot.flash.locked"))) r.findings.add("prop_flash_unlocked");
        if ("unlocked".equalsIgnoreCase(r.systemProps.get("ro.boot.vbmeta.device_state"))) {
            r.findings.add("prop_vbmeta_unlocked");
        }
        if ("1".equals(r.systemProps.get("ro.debuggable"))) r.findings.add("prop_ro_debuggable");
        if ("running".equalsIgnoreCase(r.systemProps.get("init.svc.adbd"))) r.findings.add("adbd_running");
        String usbState = r.systemProps.getOrDefault("sys.usb.state", "");
        if (usbState.contains("adb")) r.findings.add("usb_state_adb");

        if (Integer.valueOf(1).equals(r.settings.get("adbEnabled"))) r.findings.add("adb_enabled");
        if (Integer.valueOf(1).equals(r.settings.get("adbWifiEnabled"))) r.findings.add("adb_wifi_enabled");
        if (Integer.valueOf(1).equals(r.settings.get("devSettingsEnabled"))) r.findings.add("dev_options_on");
        if (Float.valueOf(0f).equals(r.settings.get("animatorScale"))
                || Float.valueOf(0f).equals(r.settings.get("transitionScale"))
                || Float.valueOf(0f).equals(r.settings.get("windowAnimScale"))) {
            r.findings.add("animation_scale_zero");
        }
        if (Boolean.TRUE.equals(r.accessibility.get("uiAutomationAnomaly"))) {
            r.findings.add("ui_automation_anomaly");
        }
        if (Boolean.TRUE.equals(r.accessPrivate.get("isUiAutomationEnabled"))) {
            r.findings.add("private_ui_automation_on");
        }
        if (Integer.valueOf(1).equals(r.accessibility.get("gestureCapableServices"))
                || (r.accessibility.get("gestureCapableServices") instanceof Integer n && n > 0)) {
            r.findings.add("a11y_can_perform_gestures");
        }
        if (r.virtualDisplayCount > 0) r.findings.add("virtual_display:" + r.virtualDisplayCount);
        if (Boolean.TRUE.equals(r.mediaRoute.get("presentationActive"))) r.findings.add("media_route_presentation");
        if (r.virtualInputCount > 0) r.findings.add("virtual_input:" + r.virtualInputCount);
        if (r.externalInputCount > 0) r.findings.add("external_input:" + r.externalInputCount);
        if ("usb".equals(r.battery.get("plugged"))) r.findings.add("usb_plugged");
        if (Boolean.TRUE.equals(r.network.get("vpn"))) r.findings.add("vpn_active");
        if (Boolean.TRUE.equals(r.network.get("proxyActive"))) r.findings.add("http_proxy_active");

        if (Boolean.TRUE.equals(r.sandbox.get("debuggerConnected"))) r.findings.add("debugger_connected");
        String tracer = String.valueOf(r.sandbox.getOrDefault("tracerPid", "0"));
        if (!"0".equals(tracer) && !"n/a".equals(tracer)) r.findings.add("tracer_pid:" + tracer);
        if (Boolean.TRUE.equals(r.sandbox.get("testHarness"))) r.findings.add("user_test_harness");
        if (Boolean.TRUE.equals(r.sandbox.get("kernelKsuHint"))) r.findings.add("kernel_ksu_hint");
        if (!String.valueOf(r.sandbox.getOrDefault("mapsHookHits", "")).isEmpty()) r.findings.add("maps_hook_hit");
        if (!String.valueOf(r.sandbox.getOrDefault("mountsHits", "")).isEmpty()) r.findings.add("mounts_root_hit");
        if (r.sandbox.get("suspiciousOverlayMounts") instanceof Integer ov && ov > 0) {
            r.findings.add("suspicious_overlay_mounts:" + ov);
        }
        if (!String.valueOf(r.sandbox.getOrDefault("pathsExists", "")).isEmpty()) r.findings.add("root_path_exists");
        if (Boolean.TRUE.equals(r.sandbox.get("stackHookHit"))) r.findings.add("stack_hook_hit");
        if (Boolean.TRUE.equals(r.installer.get("sideloaded"))) r.findings.add("sideloaded_apk");
        if (Boolean.TRUE.equals(r.installer.get("debuggable"))) r.findings.add("app_debuggable");
    }

    private static void collectSettings(Context ctx, Report r) {
        ContentResolver cr = ctx.getContentResolver();
        r.settings.put("adbEnabled", globalInt(cr, Settings.Global.ADB_ENABLED));
        r.settings.put("adbWifiEnabled", globalInt(cr, "adb_wifi_enabled"));
        r.settings.put("devSettingsEnabled", globalInt(cr, Settings.Global.DEVELOPMENT_SETTINGS_ENABLED));
        r.settings.put("stayOnPlugged", globalInt(cr, Settings.Global.STAY_ON_WHILE_PLUGGED_IN));
        r.settings.put("verifyAdbInstalls", globalInt(cr, "verifier_verify_adb_installs"));
        r.settings.put("windowAnimScale", globalFloat(cr, Settings.Global.WINDOW_ANIMATION_SCALE));
        r.settings.put("transitionScale", globalFloat(cr, Settings.Global.TRANSITION_ANIMATION_SCALE));
        r.settings.put("animatorScale", globalFloat(cr, Settings.Global.ANIMATOR_DURATION_SCALE));
        r.settings.put("defaultIme", secureString(cr, Settings.Secure.DEFAULT_INPUT_METHOD));
    }

    private static void collectAccessibility(Context ctx, Report r) {
        ContentResolver cr = ctx.getContentResolver();
        AccessibilityManager am = ctx.getSystemService(AccessibilityManager.class);
        boolean mgrEnabled = am != null && am.isEnabled();
        boolean touchExplore = am != null && am.isTouchExplorationEnabled();
        Integer settingsEnabled = secureInt(cr, Settings.Secure.ACCESSIBILITY_ENABLED);
        String servicesStr = secureString(cr, Settings.Secure.ENABLED_ACCESSIBILITY_SERVICES);
        int settingsServices = (servicesStr == null || servicesStr.trim().isEmpty())
                ? 0 : servicesStr.split(":").length;

        int enabledCount = 0;
        int installedCount = 0;
        int gestureCapable = 0;
        int windowCapable = 0;
        int screenshotCapable = 0;
        if (am != null) {
            try {
                List<AccessibilityServiceInfo> enabled =
                        am.getEnabledAccessibilityServiceList(AccessibilityServiceInfo.FEEDBACK_ALL_MASK);
                enabledCount = enabled.size();
                for (AccessibilityServiceInfo info : enabled) {
                    int caps = info.getCapabilities();
                    if ((caps & AccessibilityServiceInfo.CAPABILITY_CAN_PERFORM_GESTURES) != 0) gestureCapable++;
                    if ((caps & AccessibilityServiceInfo.CAPABILITY_CAN_RETRIEVE_WINDOW_CONTENT) != 0) windowCapable++;
                    if (SDK_INT >= 30 && (caps & AccessibilityServiceInfo.CAPABILITY_CAN_TAKE_SCREENSHOT) != 0) {
                        screenshotCapable++;
                    }
                }
                installedCount = am.getInstalledAccessibilityServiceList().size();
            } catch (RuntimeException ignored) {
            }
        }
        // Classic UiAutomation signature: AccessibilityManager reports enabled=true,
        // yet enabled service list and Settings.Secure list are empty.
        boolean uiAutomationAnomaly = mgrEnabled && enabledCount == 0 && settingsServices == 0;

        r.accessibility.put("managerEnabled", mgrEnabled);
        r.accessibility.put("touchExploration", touchExplore);
        r.accessibility.put("settingsEnabled", settingsEnabled);
        r.accessibility.put("settingsServiceCount", settingsServices);
        r.accessibility.put("enabledServiceCount", enabledCount);
        r.accessibility.put("installedServiceCount", installedCount);
        r.accessibility.put("gestureCapableServices", gestureCapable);
        r.accessibility.put("windowCapableServices", windowCapable);
        r.accessibility.put("screenshotCapableServices", screenshotCapable);
        r.accessibility.put("uiAutomationAnomaly", uiAutomationAnomaly);
    }

    private static void collectBattery(Context ctx, Report r) {
        try {
            Intent intent = ctx.registerReceiver(null, new IntentFilter(Intent.ACTION_BATTERY_CHANGED));
            if (intent == null) {
                r.battery.put("status", "unavailable");
                return;
            }
            int plugged = intent.getIntExtra(BatteryManager.EXTRA_PLUGGED, 0);
            String pluggedName = switch (plugged) {
                case BatteryManager.BATTERY_PLUGGED_USB -> "usb";
                case BatteryManager.BATTERY_PLUGGED_AC -> "ac";
                case BatteryManager.BATTERY_PLUGGED_WIRELESS -> "wireless";
                case 0 -> "none";
                default -> "other:" + plugged;
            };
            int level = intent.getIntExtra(BatteryManager.EXTRA_LEVEL, -1);
            int scale = intent.getIntExtra(BatteryManager.EXTRA_SCALE, 100);
            int temp = intent.getIntExtra(BatteryManager.EXTRA_TEMPERATURE, 0);
            r.battery.put("plugged", pluggedName);
            r.battery.put("percent", scale > 0 ? Math.round(level * 100f / scale) : -1);
            r.battery.put("tempC", temp / 10f);
        } catch (RuntimeException e) {
            r.battery.put("status", "error");
        }
    }

    private static void collectNetwork(Context ctx, Report r) {
        boolean vpn = false;
        boolean wifi = false;
        boolean cellular = false;
        boolean proxyActive = false;
        String proxyDesc = "";
        try {
            ConnectivityManager cm = ctx.getSystemService(ConnectivityManager.class);
            if (cm != null) {
                Network active = cm.getActiveNetwork();
                NetworkCapabilities caps = active != null ? cm.getNetworkCapabilities(active) : null;
                if (caps != null) {
                    vpn = caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN);
                    wifi = caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI);
                    cellular = caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR);
                }
                ProxyInfo proxy = cm.getDefaultProxy();
                if (proxy != null && proxy.getHost() != null && !proxy.getHost().isEmpty()) {
                    proxyActive = true;
                    proxyDesc = proxy.getHost() + ":" + proxy.getPort();
                }
            }
        } catch (SecurityException e) {
            r.network.put("status", "permissionDenied");
        } catch (RuntimeException e) {
            r.network.put("status", "error");
        }
        String sysHost = System.getProperty("http.proxyHost");
        if (!proxyActive && sysHost != null && !sysHost.isEmpty()) {
            proxyActive = true;
            proxyDesc = sysHost + ":" + System.getProperty("http.proxyPort", "");
        }
        r.network.put("wifi", wifi);
        r.network.put("cellular", cellular);
        r.network.put("vpn", vpn);
        r.network.put("proxyActive", proxyActive);
        if (!proxyDesc.isEmpty()) r.network.put("proxy", proxyDesc);
    }

    private static void collectInstaller(Context ctx, Report r) {
        String installer = null;
        try {
            if (SDK_INT >= 30) {
                InstallSourceInfo src = ctx.getPackageManager().getInstallSourceInfo(ctx.getPackageName());
                installer = src.getInstallingPackageName();
            } else {
                @SuppressWarnings("deprecation")
                String legacy = ctx.getPackageManager().getInstallerPackageName(ctx.getPackageName());
                installer = legacy;
            }
        } catch (Throwable ignored) {
        }
        boolean debuggable = (ctx.getApplicationInfo().flags & ApplicationInfo.FLAG_DEBUGGABLE) != 0;
        boolean sideloaded = installer == null || installer.isEmpty() || installer.equals("com.android.shell");
        r.installer.put("installer", installer == null ? "none" : installer);
        r.installer.put("sideloaded", sideloaded);
        r.installer.put("debuggable", debuggable);
    }

    private static void collectDisplays(Context ctx, Report r) {
        DisplayManager dm = ctx.getSystemService(DisplayManager.class);
        if (dm != null) {
            for (Display d : dm.getDisplays()) {
                Map<String, Object> item = new LinkedHashMap<>();
                item.put("id", d.getDisplayId());
                item.put("name", d.getName());
                item.put("state", d.getState());
                item.put("refreshHz", Math.round(d.getRefreshRate()));
                int flags = d.getFlags();
                item.put("flags", flags);
                boolean isPrivate = (flags & Display.FLAG_PRIVATE) != 0;
                boolean isPresentation = (flags & Display.FLAG_PRESENTATION) != 0;
                item.put("private", isPrivate);
                item.put("presentation", isPresentation);
                Map<String, Object> hidden = PrivateProbe.displayInfo(d);
                item.put("infoStatus", hidden.get("status"));
                if ("ok".equals(hidden.get("status"))) {
                    item.put("type", hidden.get("type"));
                    item.put("ownerPackage", hidden.get("ownerPackage"));
                    item.put("ownerUid", hidden.get("ownerUid"));
                    // Display.TYPE_VIRTUAL == 5, TYPE_WIFI == 3, TYPE_OVERLAY == 4
                    Object type = hidden.get("type");
                    if (type instanceof Integer t && (t == 5 || t == 3 || t == 4)) {
                        r.virtualDisplayCount++;
                    }
                } else if (d.getDisplayId() != Display.DEFAULT_DISPLAY) {
                    r.virtualDisplayCount++;
                }
                r.displays.add(item);
            }
        }
        try {
            MediaRouter mr = ctx.getSystemService(MediaRouter.class);
            if (mr != null) {
                MediaRouter.RouteInfo route = mr.getSelectedRoute(MediaRouter.ROUTE_TYPE_LIVE_VIDEO);
                boolean active = route != null && route.getPresentationDisplay() != null;
                r.mediaRoute.put("presentationActive", active);
                if (route != null && route.getName() != null) {
                    r.mediaRoute.put("routeName", route.getName().toString());
                }
            }
        } catch (RuntimeException e) {
            r.mediaRoute.put("status", "error");
        }
    }

    private static void collectInputDevices(Context ctx, Report r) {
        InputManager im = ctx.getSystemService(InputManager.class);
        if (im == null) return;
        for (int id : im.getInputDeviceIds()) {
            InputDevice dev = im.getInputDevice(id);
            if (dev == null) continue;
            Map<String, Object> item = new LinkedHashMap<>();
            boolean virtual = dev.isVirtual();
            boolean builtinVirtual = virtual && id == -1 && "Virtual".equals(dev.getName());
            boolean external = SDK_INT >= 29 && dev.isExternal();
            int sources = dev.getSources();
            boolean touchscreen = (sources & InputDevice.SOURCE_TOUCHSCREEN) == InputDevice.SOURCE_TOUCHSCREEN;
            if (virtual && !builtinVirtual) r.virtualInputCount++;
            if (external) r.externalInputCount++;
            if (touchscreen) r.touchDeviceCount++;
            item.put("id", id);
            item.put("name", dev.getName());
            item.put("vendor", String.format(Locale.ROOT, "0x%04x", dev.getVendorId()));
            item.put("product", String.format(Locale.ROOT, "0x%04x", dev.getProductId()));
            item.put("virtual", virtual);
            item.put("external", external);
            item.put("touchscreen", touchscreen);
            item.put("sources", sources);
            if (touchscreen) {
                InputDevice.MotionRange p = dev.getMotionRange(MotionEvent.AXIS_PRESSURE, InputDevice.SOURCE_TOUCHSCREEN);
                InputDevice.MotionRange maj = dev.getMotionRange(MotionEvent.AXIS_TOUCH_MAJOR, InputDevice.SOURCE_TOUCHSCREEN);
                InputDevice.MotionRange min = dev.getMotionRange(MotionEvent.AXIS_TOUCH_MINOR, InputDevice.SOURCE_TOUCHSCREEN);
                InputDevice.MotionRange sz = dev.getMotionRange(MotionEvent.AXIS_SIZE, InputDevice.SOURCE_TOUCHSCREEN);
                if (p != null) {
                    item.put("pressureRange", p.getMin() + ".." + p.getMax());
                    r.declaredPressureMax = Math.max(r.declaredPressureMax, p.getMax());
                }
                if (maj != null) {
                    item.put("touchMajorRange", maj.getMin() + ".." + maj.getMax());
                    r.declaredTouchMajorMax = Math.max(r.declaredTouchMajorMax, maj.getMax());
                }
                if (min != null) item.put("touchMinorRange", min.getMin() + ".." + min.getMax());
                if (sz != null) item.put("sizeRange", sz.getMin() + ".." + sz.getMax());
            }
            r.inputDevices.add(item);
        }
    }

    private static Integer globalInt(ContentResolver cr, String key) {
        try {
            return Settings.Global.getInt(cr, key);
        } catch (Settings.SettingNotFoundException | SecurityException e) {
            return null;
        }
    }

    private static Float globalFloat(ContentResolver cr, String key) {
        try {
            return Settings.Global.getFloat(cr, key);
        } catch (Settings.SettingNotFoundException | SecurityException e) {
            return null;
        }
    }

    private static Integer secureInt(ContentResolver cr, String key) {
        try {
            return Settings.Secure.getInt(cr, key);
        } catch (Settings.SettingNotFoundException | SecurityException e) {
            return null;
        }
    }

    private static String secureString(ContentResolver cr, String key) {
        try {
            return Settings.Secure.getString(cr, key);
        } catch (SecurityException e) {
            return null;
        }
    }
}
