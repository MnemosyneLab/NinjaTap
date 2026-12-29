package com.ninjatap.observer;

import org.junit.Test;

import java.util.List;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

public class GestureTest {
    private Gesture stroke(int n, float pressure, float size) {
        Gesture g = new Gesture(30, 2, 0, 0);
        g.pointers = 1;
        g.duration = 80;
        for (int i = 0; i < n; i++) g.sample(i * 20, 0, pressure, size);
        return g;
    }

    @Test public void returnToStartStillCountsAsMotion() {
        Gesture g = stroke(3, 1, 2);
        g.sample(0, 0, 1, 2);
        assertEquals("move", g.kind(10, 500));
        assertEquals(80, g.path, 0);
    }

    @Test public void holdAndMultiAndCancelAreDistinct() {
        Gesture g = stroke(1, 2, 5);
        assertEquals("tap", g.kind(10, 500));
        g.duration = 500;
        assertEquals("hold", g.kind(10, 500));
        g.pointers = 2;
        assertEquals("multi", g.kind(10, 500));
        g.cancelled = true;
        assertEquals("cancel", g.kind(10, 500));
    }

    @Test public void spansKeepFirstAndLastDistance() {
        Gesture g = stroke(1, 4, 8);
        g.span(120);
        g.span(320);
        g.span(275);
        assertEquals(120, g.firstSpan, 0);
        assertEquals(275, g.lastSpan, 0);
    }

    @Test public void variationOnEitherAxisMatters() {
        Gesture g = stroke(6, 1, 2);
        assertEquals("constant", g.axes(2));
        g.sample(101, 0, 1.01f, 2);
        assertEquals("varying", g.axes(2));
        g = stroke(6, 1, 2);
        g.sample(101, 0, 1, 3);
        assertEquals("varying", g.axes(2));
    }

    @Test public void insufficientOrMissingDataIsNotAConstantAxisHit() {
        assertEquals("n/a", stroke(6, 0, 1).axes(1));
        assertEquals("n/a", stroke(6, 1, 0).axes(1));
        assertEquals("n/a", stroke(5, 1, 1).axes(1));
        assertEquals("n/a", stroke(6, 1, 1).axes(3));
        Gesture g = stroke(6, 1, 1);
        g.duration = 79;
        assertEquals("n/a", g.axes(1));
        g.duration++;
        g.pointers = 2;
        assertEquals("n/a", g.axes(1));
        g.pointers = 1;
        g.cancelled = true;
        assertEquals("n/a", g.axes(1));
    }

    @Test public void consecutiveExactTapsResetOnMovementOrTimeout() {
        Gesture.Repeats r = new Gesture.Repeats();
        for (int i = 1; i <= 4; i++) assertEquals(i, r.accept(new Gesture(i * 2000, 0, 1, 1), "tap"));
        assertEquals(1, r.accept(new Gesture(10001, 0, 1, 1), "tap"));
        assertEquals(1, r.accept(new Gesture(10500, 0, 1.125f, 1), "tap"));
        assertEquals(0, r.accept(new Gesture(11000, 0, 1.125f, 1), "cancel"));
        assertEquals(1, r.accept(new Gesture(11500, 0, 1.125f, 1), "tap"));
    }

    @Test public void straightLineAndIntegerCoordsTriggerKinematicsAnomalies() {
        Gesture g = new Gesture(100, 0, 100f, 200f);
        g.pointers = 1;
        g.duration = 200;
        for (int i = 0; i < 10; i++) {
            g.sample(100 + i * 20L, 100f + i * 20f, 200f + i * 10f, 1f, 10f, 5f, 5f, 5f, 0f);
        }
        assertEquals(1.0f, g.straightness(), 0.001f);
        assertEquals(0.0f, g.maxDeviationPx(), 0.01f);
        assertEquals(0.0f, g.subpixelRatio(), 0.001f);
        assertEquals(20.0f, g.dtMeanMs(), 0.01f);
        assertEquals(0.0f, g.dtStdMs(), 0.01f);
        assertEquals("flat", g.pressureCurve());

        List<String> flags = g.anomalies("move", "constant", "virtual", -1, "finger",
                "verified", "unverified", false, false, 0, "still", 20, false, false, true);
        assertTrue(flags.contains("virtual_device"));
        assertTrue(flags.contains("unverified_up"));
        assertTrue(flags.contains("generated_flag"));
        assertTrue(flags.contains("constant_axes"));
        assertTrue(flags.contains("laser_straight"));
        assertTrue(flags.contains("integer_coords"));
        assertTrue(flags.contains("no_history_batch"));
        assertTrue(flags.contains("imu_still"));
        assertTrue(flags.contains("fast_inter_gap"));

        Gesture adbTap = new Gesture(200, 0, 500f, 500f);
        adbTap.pointers = 1;
        adbTap.duration = 0;
        adbTap.sample(200, 500f, 500f, 1f, 1f, 0f, 0f, 0f, 0f);
        adbTap.sample(200, 500f, 500f, 0f, 1f, 0f, 0f, 0f, 0f);
        List<String> tapFlags = adbTap.anomalies("tap", "n/a", "virtual", -1, "finger",
                "verified", "verified", false, false, 1, "still", -1, false, false, false);
        assertTrue(tapFlags.contains("zero_touch_major"));
        assertTrue(tapFlags.contains("zero_duration_tap"));
        assertEquals(1, adbTap.dtZeroCount);
        assertFalse(tapFlags.contains("dup_timestamps:1"));
    }

    @Test public void curvedSubpixelBellGestureStaysClean() {
        Gesture g = new Gesture(100, 0, 100.125f, 200.25f);
        g.pointers = 1;
        g.duration = 250;
        g.history = 4;
        float[] pressures = {2.1f, 4.5f, 6.0f, 5.9f, 5.5f, 3.2f, 1.8f};
        for (int i = 0; i < pressures.length; i++) {
            float curve = (float) Math.sin(i * Math.PI / (pressures.length - 1)) * 18.5f;
            g.sample(100 + i * 35L, 100.125f + i * 30.25f, 200.25f + curve,
                    pressures[i], 150f + i * 5f, 20f, 18f, 20f, 0.1f * i);
        }
        assertEquals("bell", g.pressureCurve());
        assertTrue(g.maxDeviationPx() > 15f);
        assertEquals(1.0f, g.subpixelRatio(), 0.001f);
        List<String> flags = g.anomalies("move", "varying", "internal", 6, "finger",
                "verified", "verified", false, false, 0, "active", 400, false, false, false);
        assertTrue(flags.isEmpty());
        assertFalse(flags.contains("laser_straight"));
    }
}
