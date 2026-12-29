package com.ninjatap.observer;

import android.content.Context;
import android.hardware.Sensor;
import android.hardware.SensorEvent;
import android.hardware.SensorEventListener;
import android.hardware.SensorManager;

import java.util.Locale;

/**
 * Foreground-only IMU (linear acceleration / accelerometer, gyroscope, gravity) ring buffer.
 * Correlates physical micro-impulses and device stillness with touch event windows.
 * Requires zero permissions.
 */
final class SensorMonitor implements SensorEventListener {
    private static final int CAPACITY = 192;
    private final SensorManager manager;
    private final Sensor linearAccel, rawAccel, gyro, gravity;
    private final long[] accelTs = new long[CAPACITY];
    private final float[] accelMag = new float[CAPACITY];
    private int accelHead, accelCount;
    private final long[] gyroTs = new long[CAPACITY];
    private final float[] gyroMag = new float[CAPACITY];
    private int gyroHead, gyroCount;
    private final float[] gravEst = {0f, 0f, 9.81f};
    private boolean hasGravEst;
    private volatile float lastTiltDeg = -1f;
    private volatile float lastGyroMag = -1f;
    private volatile float lastAccelMag = -1f;
    private boolean active;

    static final class Correlation {
        final String state;
        final int samples;
        final float accelPeak;
        final float accelBaseline;
        final float gyroPeak;
        final float gyroBaseline;
        final int tiltDeg;

        Correlation(String state, int samples, float accelPeak, float accelBaseline,
                    float gyroPeak, float gyroBaseline, int tiltDeg) {
            this.state = state;
            this.samples = samples;
            this.accelPeak = accelPeak;
            this.accelBaseline = accelBaseline;
            this.gyroPeak = gyroPeak;
            this.gyroBaseline = gyroBaseline;
            this.tiltDeg = tiltDeg;
        }
    }

    SensorMonitor(Context context) {
        manager = context.getSystemService(SensorManager.class);
        linearAccel = manager != null ? manager.getDefaultSensor(Sensor.TYPE_LINEAR_ACCELERATION) : null;
        rawAccel = manager != null ? manager.getDefaultSensor(Sensor.TYPE_ACCELEROMETER) : null;
        gyro = manager != null ? manager.getDefaultSensor(Sensor.TYPE_GYROSCOPE) : null;
        gravity = manager != null ? manager.getDefaultSensor(Sensor.TYPE_GRAVITY) : null;
    }

    boolean hasAccel() { return linearAccel != null || rawAccel != null; }
    boolean hasGyro() { return gyro != null; }

    void start() {
        if (manager == null || active) return;
        active = true;
        synchronized (this) {
            accelHead = accelCount = gyroHead = gyroCount = 0;
        }
        Sensor accelToUse = linearAccel != null ? linearAccel : rawAccel;
        if (accelToUse != null) manager.registerListener(this, accelToUse, SensorManager.SENSOR_DELAY_GAME);
        if (gyro != null) manager.registerListener(this, gyro, SensorManager.SENSOR_DELAY_GAME);
        if (gravity != null) manager.registerListener(this, gravity, SensorManager.SENSOR_DELAY_GAME);
        else if (linearAccel != null && rawAccel != null) {
            manager.registerListener(this, rawAccel, SensorManager.SENSOR_DELAY_UI);
        }
    }

    void stop() {
        if (manager == null || !active) return;
        active = false;
        manager.unregisterListener(this);
    }

    @Override public void onSensorChanged(SensorEvent event) {
        if (!active || event == null || event.values == null || event.values.length < 3) return;
        int type = event.sensor.getType();
        float x = event.values[0], y = event.values[1], z = event.values[2];
        if (type == Sensor.TYPE_LINEAR_ACCELERATION) {
            float mag = (float) Math.sqrt(x * x + y * y + z * z);
            lastAccelMag = mag;
            recordAccel(event.timestamp, mag);
        } else if (type == Sensor.TYPE_ACCELEROMETER) {
            if (!hasGravEst) {
                gravEst[0] = x;
                gravEst[1] = y;
                gravEst[2] = z;
                hasGravEst = true;
            } else {
                float alpha = 0.85f;
                gravEst[0] = alpha * gravEst[0] + (1f - alpha) * x;
                gravEst[1] = alpha * gravEst[1] + (1f - alpha) * y;
                gravEst[2] = alpha * gravEst[2] + (1f - alpha) * z;
            }
            if (gravity == null) updateTilt(gravEst[0], gravEst[1], gravEst[2]);
            if (linearAccel == null) {
                float lx = x - gravEst[0], ly = y - gravEst[1], lz = z - gravEst[2];
                float mag = (float) Math.sqrt(lx * lx + ly * ly + lz * lz);
                lastAccelMag = mag;
                recordAccel(event.timestamp, mag);
            }
        } else if (type == Sensor.TYPE_GRAVITY) {
            updateTilt(x, y, z);
        } else if (type == Sensor.TYPE_GYROSCOPE) {
            float mag = (float) Math.sqrt(x * x + y * y + z * z);
            lastGyroMag = mag;
            recordGyro(event.timestamp, mag);
        }
    }

    @Override public void onAccuracyChanged(Sensor sensor, int accuracy) {}

    private void updateTilt(float gx, float gy, float gz) {
        double norm = Math.sqrt(gx * gx + gy * gy + gz * gz);
        if (norm > 1.0) {
            double cos = Math.min(1.0, Math.abs(gz) / norm);
            lastTiltDeg = (float) Math.toDegrees(Math.acos(cos));
        }
    }

    private synchronized void recordAccel(long ts, float mag) {
        accelTs[accelHead] = ts;
        accelMag[accelHead] = mag;
        accelHead = (accelHead + 1) % CAPACITY;
        if (accelCount < CAPACITY) accelCount++;
    }

    private synchronized void recordGyro(long ts, float mag) {
        gyroTs[gyroHead] = ts;
        gyroMag[gyroHead] = mag;
        gyroHead = (gyroHead + 1) % CAPACITY;
        if (gyroCount < CAPACITY) gyroCount++;
    }

    /** Correlate sensor samples around a touch gesture [downElapsedNs, upElapsedNs]. */
    synchronized Correlation correlate(long downElapsedNs, long upElapsedNs) {
        long preStart = downElapsedNs - 260_000_000L;
        long preEnd = downElapsedNs - 50_000_000L;
        long winStart = downElapsedNs - 45_000_000L;
        long winEnd = Math.max(upElapsedNs + 25_000_000L, downElapsedNs + 120_000_000L);

        float accelPeak = 0f, accelBase = 0f;
        int accelWinN = 0, accelBaseN = 0;
        for (int i = 0; i < accelCount; i++) {
            long t = accelTs[i];
            float v = accelMag[i];
            if (t >= winStart && t <= winEnd) {
                if (v > accelPeak) accelPeak = v;
                accelWinN++;
            } else if (t >= preStart && t <= preEnd) {
                accelBase += v;
                accelBaseN++;
            }
        }
        float gyroPeak = 0f, gyroBase = 0f;
        int gyroWinN = 0, gyroBaseN = 0;
        for (int i = 0; i < gyroCount; i++) {
            long t = gyroTs[i];
            float v = gyroMag[i];
            if (t >= winStart && t <= winEnd) {
                if (v > gyroPeak) gyroPeak = v;
                gyroWinN++;
            } else if (t >= preStart && t <= preEnd) {
                gyroBase += v;
                gyroBaseN++;
            }
        }
        int totalSamples = Math.max(accelWinN, gyroWinN);
        float aBaseMean = accelBaseN > 0 ? accelBase / accelBaseN : 0f;
        float gBaseMean = gyroBaseN > 0 ? gyroBase / gyroBaseN : 0f;
        String state = classify(accelWinN, accelPeak, gyroWinN, gyroPeak);
        return new Correlation(state, totalSamples, round4(accelPeak), round4(aBaseMean),
                round4(gyroPeak), round4(gBaseMean), Math.round(lastTiltDeg));
    }

    static String classify(int accelSamples, float accelPeak, int gyroSamples, float gyroPeak) {
        if (accelSamples < 2 && gyroSamples < 2) return "n/a";
        boolean accelStill = accelSamples < 2 || accelPeak < 0.08f;
        boolean gyroStill = gyroSamples < 2 || gyroPeak < 0.015f;
        if (accelStill && gyroStill) return "still";
        boolean accelMicro = accelSamples < 2 || accelPeak < 0.25f;
        boolean gyroMicro = gyroSamples < 2 || gyroPeak < 0.06f;
        if (accelMicro && gyroMicro) return "micro";
        return "active";
    }

    String liveSummary() {
        if (!hasAccel() && !hasGyro()) return "无可用 IMU 传感器";
        String tilt = lastTiltDeg >= 0 ? Math.round(lastTiltDeg) + "°" : "-";
        String g = lastGyroMag >= 0 ? String.format(Locale.ROOT, "%.4f", lastGyroMag) : "-";
        String a = lastAccelMag >= 0 ? String.format(Locale.ROOT, "%.3f", lastAccelMag) : "-";
        return "IMU 倾角 " + tilt + " · 陀螺 " + g + " rad/s · 线加速 " + a + " m/s²";
    }

    private static float round4(float v) {
        return Math.round(v * 10000f) / 10000f;
    }
}
