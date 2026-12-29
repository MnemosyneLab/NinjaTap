package com.ninjatap.observer;

import java.util.ArrayList;
import java.util.List;

/** One contact sequence. Follow the initial pointer ID even when Android reorders indices. */
final class Gesture {
    private static final int MAX_POINTS = 512;
    final long start;
    final int pointer;
    final float x0, y0;
    float x, y, maxTravel, minPressure = Float.MAX_VALUE, maxPressure = -Float.MAX_VALUE;
    float minSize = Float.MAX_VALUE, maxSize = -Float.MAX_VALUE;
    float minTouchMajor = Float.MAX_VALUE, maxTouchMajor = -Float.MAX_VALUE;
    float minTouchMinor = Float.MAX_VALUE, maxTouchMinor = -Float.MAX_VALUE;
    float minToolMajor = Float.MAX_VALUE, maxToolMajor = -Float.MAX_VALUE;
    float minOrient = Float.MAX_VALUE, maxOrient = -Float.MAX_VALUE;
    float pressureStart = -1f, pressureEnd = -1f;
    double path;
    Float firstSpan, lastSpan;
    int samples, history, pointers, flags;
    int subpixelSamples;
    long duration;
    boolean cancelled;

    // Timing & velocity kinematics
    private long lastTime = Long.MIN_VALUE;
    int dtCount, dtZeroCount;
    long dtMin = Long.MAX_VALUE, dtMax = 0;
    double dtSum, dtSqSum;
    float peakVelPxS, endVelPxS;

    // Sampled trajectory points for straightness / perpendicular deviation analysis
    private final float[] ptsX = new float[MAX_POINTS];
    private final float[] ptsY = new float[MAX_POINTS];
    private int ptsCount;

    Gesture(long start, int pointer, float x, float y) {
        this.start = start;
        this.pointer = pointer;
        this.x0 = this.x = x;
        this.y0 = this.y = y;
    }

    void span(float distance) {
        if (firstSpan == null) firstSpan = distance;
        lastSpan = distance;
    }

    void sample(float x, float y, float pressure, float size) {
        sample(Long.MIN_VALUE, x, y, pressure, size, 0f, 0f, 0f, 0f);
    }

    void sample(long timeMs, float x, float y, float pressure, float size,
                float touchMajor, float touchMinor, float toolMajor, float orientation) {
        double step = samples == 0 ? 0.0 : Math.hypot(x - this.x, y - this.y);
        if (samples == 0) pressureStart = pressure;
        pressureEnd = pressure;
        samples++;
        path += step;
        maxTravel = Math.max(maxTravel, (float) Math.hypot(x - x0, y - y0));
        minPressure = Math.min(minPressure, pressure);
        maxPressure = Math.max(maxPressure, pressure);
        minSize = Math.min(minSize, size);
        maxSize = Math.max(maxSize, size);
        minTouchMajor = Math.min(minTouchMajor, touchMajor);
        maxTouchMajor = Math.max(maxTouchMajor, touchMajor);
        minTouchMinor = Math.min(minTouchMinor, touchMinor);
        maxTouchMinor = Math.max(maxTouchMinor, touchMinor);
        minToolMajor = Math.min(minToolMajor, toolMajor);
        maxToolMajor = Math.max(maxToolMajor, toolMajor);
        minOrient = Math.min(minOrient, orientation);
        maxOrient = Math.max(maxOrient, orientation);

        if (x != Math.rint(x) || y != Math.rint(y)) subpixelSamples++;
        if (ptsCount < MAX_POINTS) {
            ptsX[ptsCount] = x;
            ptsY[ptsCount] = y;
            ptsCount++;
        }

        if (timeMs != Long.MIN_VALUE) {
            if (lastTime != Long.MIN_VALUE) {
                long dt = timeMs - lastTime;
                if (dt >= 0) {
                    dtCount++;
                    if (dt == 0) dtZeroCount++;
                    if (dt < dtMin) dtMin = dt;
                    if (dt > dtMax) dtMax = dt;
                    dtSum += dt;
                    dtSqSum += (double) dt * dt;
                    if (dt > 0) {
                        float vel = (float) (step * 1000.0 / dt);
                        if (vel > peakVelPxS) peakVelPxS = vel;
                        endVelPxS = vel;
                    }
                }
            }
            lastTime = timeMs;
        }
        this.x = x;
        this.y = y;
    }

    String kind(int slop, int longPressMs) {
        if (cancelled) return "cancel";
        if (pointers > 1) return "multi";
        if (maxTravel > slop) return "move";
        return duration >= longPressMs ? "hold" : "tap";
    }

    // These are descriptive thresholds, never a determination of who supplied input.
    String axes(float density) {
        if (cancelled || pointers != 1 || duration < 80 || path < 48 * density
                || samples < 6 || minPressure <= 0 || minSize <= 0) return "n/a";
        return minPressure == maxPressure && minSize == maxSize ? "constant" : "varying";
    }

    String pressureCurve() {
        if (samples == 0 || maxPressure <= 0f) return "zero";
        if (samples <= 2) return "single";
        if (minPressure == maxPressure) return "flat";
        if (maxPressure > pressureStart * 1.05f && maxPressure > pressureEnd * 1.05f) return "bell";
        if (pressureEnd > pressureStart * 1.05f) return "rise";
        if (pressureStart > pressureEnd * 1.05f) return "fall";
        return "mixed";
    }

    double chordPx() {
        return Math.hypot(x - x0, y - y0);
    }

    float straightness() {
        if (path <= 0.001) return 1f;
        return Math.round((float) Math.min(1.0, chordPx() / path) * 1000f) / 1000f;
    }

    /** Maximum perpendicular distance (px) from any sampled point to segment (x0,y0)->(x,y). */
    float maxDeviationPx() {
        if (ptsCount < 3) return 0f;
        double dx = x - x0;
        double dy = y - y0;
        double len = Math.hypot(dx, dy);
        if (len < 1.0) return 0f;
        double maxDist = 0.0;
        for (int i = 1; i < ptsCount - 1; i++) {
            double dist = Math.abs(dy * (ptsX[i] - x0) - dx * (ptsY[i] - y0)) / len;
            if (dist > maxDist) maxDist = dist;
        }
        return Math.round((float) maxDist * 100f) / 100f;
    }

    float subpixelRatio() {
        if (samples == 0) return 0f;
        return Math.round((float) subpixelSamples / samples * 1000f) / 1000f;
    }

    float dtMeanMs() {
        if (dtCount == 0) return 0f;
        return Math.round((float) (dtSum / dtCount) * 100f) / 100f;
    }

    float dtStdMs() {
        if (dtCount < 2) return 0f;
        double mean = dtSum / dtCount;
        double var = Math.max(0.0, dtSqSum / dtCount - mean * mean);
        return Math.round((float) Math.sqrt(var) * 100f) / 100f;
    }

    List<String> anomalies(String kind, String axes, String device, int deviceId, String tool,
                           String downVerify, String upVerify, boolean covered, Boolean partial,
                           int streak, String imuState, long interGapMs, boolean verifiedMismatch,
                           boolean tainted, boolean generatedFlag) {
        List<String> flagsOut = new ArrayList<>();
        if ("virtual".equals(device) || deviceId <= 0) flagsOut.add("virtual_device");
        if ("unverified".equals(downVerify)) flagsOut.add("unverified_down");
        if ("unverified".equals(upVerify)) flagsOut.add("unverified_up");
        if (verifiedMismatch) flagsOut.add("verified_mismatch");
        if (covered) flagsOut.add("obscured");
        if (Boolean.TRUE.equals(partial)) flagsOut.add("partially_obscured");
        if (generatedFlag) flagsOut.add("generated_flag");
        if (tainted) flagsOut.add("tainted_flag");
        if (streak >= 4) flagsOut.add("same_point_streak:" + streak);
        if ("constant".equals(axes)) flagsOut.add("constant_axes");
        if (maxPressure <= 0f || maxSize <= 0f) flagsOut.add("zero_contact_axis");
        if ("finger".equals(tool) && maxTouchMajor <= 0f) flagsOut.add("zero_touch_major");
        if ("tap".equals(kind) && duration <= 5) flagsOut.add("zero_duration_tap");
        if ("move".equals(kind) && path >= 100.0 && samples >= 6 && maxDeviationPx() < 1.0f) {
            flagsOut.add("laser_straight");
        }
        if ("move".equals(kind) && samples >= 6 && subpixelSamples == 0) {
            flagsOut.add("integer_coords");
        }
        if ("move".equals(kind) && samples >= 10 && duration >= 150 && history == 0) {
            flagsOut.add("no_history_batch");
        }
        // dtZero is logged as neutral telemetry; real Android/MagicOS touch resampling
        // produces duplicate timestamps on ~23% of real human gestures.
        if ("still".equals(imuState)) flagsOut.add("imu_still");
        if (interGapMs >= 0 && interGapMs < 35) flagsOut.add("fast_inter_gap");
        return flagsOut;
    }

    static final class Repeats {
        private long last;
        private float x, y;
        private int count;

        int accept(Gesture g, String kind) {
            if (!kind.equals("tap")) return count = 0;
            long gap = g.start - last;
            count = (gap >= 0 && gap <= 2000 && x == g.x0 && y == g.y0) ? count + 1 : 1;
            last = g.start;
            x = g.x0;
            y = g.y0;
            return count;
        }
    }
}
