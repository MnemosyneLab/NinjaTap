package com.ninjatap.observer;

/** One contact sequence. Follow the initial pointer ID even when Android reorders indices. */
final class Gesture {
    final long start;
    final int pointer;
    final float x0, y0;
    float x, y, maxTravel, minPressure = Float.MAX_VALUE, maxPressure = -Float.MAX_VALUE;
    float minSize = Float.MAX_VALUE, maxSize = -Float.MAX_VALUE;
    double path;
    Float firstSpan, lastSpan;
    int samples, history, pointers, flags;
    long duration;
    boolean cancelled;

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
        samples++;
        path += Math.hypot(x - this.x, y - this.y);
        maxTravel = Math.max(maxTravel, (float) Math.hypot(x - x0, y - y0));
        minPressure = Math.min(minPressure, pressure);
        maxPressure = Math.max(maxPressure, pressure);
        minSize = Math.min(minSize, size);
        maxSize = Math.max(maxSize, size);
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
