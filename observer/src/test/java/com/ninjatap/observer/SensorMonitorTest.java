package com.ninjatap.observer;

import org.junit.Test;

import static org.junit.Assert.assertEquals;

public class SensorMonitorTest {
    @Test public void classifiesInsufficientStillMicroAndActive() {
        assertEquals("n/a", SensorMonitor.classify(0, 0f, 1, 0.001f));
        assertEquals("still", SensorMonitor.classify(3, 0.02f, 3, 0.004f));
        assertEquals("micro", SensorMonitor.classify(3, 0.12f, 3, 0.005f));
        assertEquals("micro", SensorMonitor.classify(3, 0.02f, 3, 0.04f));
        assertEquals("active", SensorMonitor.classify(3, 0.35f, 3, 0.004f));
        assertEquals("active", SensorMonitor.classify(3, 0.02f, 3, 0.12f));
    }
}
