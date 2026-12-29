package com.ninjatap.observer;

import org.junit.Test;

import static org.junit.Assert.assertEquals;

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
}
