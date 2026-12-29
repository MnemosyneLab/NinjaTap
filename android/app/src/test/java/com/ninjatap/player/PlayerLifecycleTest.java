package com.ninjatap.player;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

import java.util.List;
import java.util.concurrent.CopyOnWriteArrayList;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.concurrent.atomic.AtomicReference;

public final class PlayerLifecycleTest {
    @Test
    public void upgradeCleanupRacingWithImmediateStartNeverKillsNewPlayer() throws Exception {
        PlayerLifecycle lifecycle = new PlayerLifecycle();
        AtomicBoolean active = new AtomicBoolean(false);
        AtomicInteger runningPid = new AtomicInteger(100); // orphaned previous player
        List<String> events = new CopyOnWriteArrayList<>();

        CountDownLatch cleanupEntered = new CountDownLatch(1);
        CountDownLatch allowCleanupKill = new CountDownLatch(1);
        AtomicReference<Throwable> failure = new AtomicReference<>();

        Thread cleanupThread = new Thread(() -> {
            try {
                boolean ran = lifecycle.cleanupIfIdle(active::get, () -> {
                    cleanupEntered.countDown();
                    try {
                        assertTrue(allowCleanupKill.await(5, TimeUnit.SECONDS));
                    } catch (InterruptedException e) {
                        Thread.currentThread().interrupt();
                        throw new AssertionError(e);
                    }
                    int killed = runningPid.getAndSet(0);
                    events.add("cleanup_kill:" + killed);
                });
                assertTrue(ran);
            } catch (Throwable error) {
                failure.set(error);
            }
        });
        cleanupThread.start();
        assertTrue(cleanupEntered.await(5, TimeUnit.SECONDS));

        // User immediately starts the player while MY_PACKAGE_REPLACED cleanup is in flight.
        active.set(true);
        CountDownLatch startLaunched = new CountDownLatch(1);
        AtomicInteger startedPid = new AtomicInteger();
        Thread startThread = new Thread(() -> {
            try {
                startLaunched.countDown();
                Integer pid = lifecycle.runSerializedStart(active::get, () -> {
                    int killed = runningPid.getAndSet(0);
                    events.add("start_kill:" + killed);
                    runningPid.set(200);
                    events.add("start_spawn:200");
                    return 200;
                });
                startedPid.set(pid == null ? 0 : pid);
            } catch (Throwable error) {
                failure.set(error);
            }
        });
        startThread.start();
        assertTrue(startLaunched.await(5, TimeUnit.SECONDS));
        // Give startThread a moment to block on the lifecycle lock before releasing cleanup.
        Thread.sleep(50);
        assertEquals("start must wait for in-flight cleanup before spawning", 100, runningPid.get());

        allowCleanupKill.countDown();
        cleanupThread.join(5000);
        startThread.join(5000);

        if (failure.get() != null) {
            throw new AssertionError(failure.get());
        }
        assertEquals(200, startedPid.get());
        assertEquals("freshly started player must stay alive", 200, runningPid.get());
        assertEquals(List.of("cleanup_kill:100", "start_kill:0", "start_spawn:200"), events);
    }

    @Test
    public void upgradeCleanupAfterImmediateStartSkipsKill() {
        PlayerLifecycle lifecycle = new PlayerLifecycle();
        AtomicBoolean active = new AtomicBoolean(true);
        AtomicInteger runningPid = new AtomicInteger(200);

        boolean ran = lifecycle.cleanupIfIdle(active::get, () -> runningPid.set(0));

        assertFalse(ran);
        assertEquals(200, runningPid.get());
    }

    @Test
    public void cancelledStartWaitingBehindCleanupDoesNotSpawn() throws Exception {
        PlayerLifecycle lifecycle = new PlayerLifecycle();
        AtomicBoolean active = new AtomicBoolean(false);
        AtomicBoolean valid = new AtomicBoolean(true);
        CountDownLatch cleanupEntered = new CountDownLatch(1);
        CountDownLatch releaseCleanup = new CountDownLatch(1);
        AtomicBoolean spawned = new AtomicBoolean(false);

        Thread cleanupThread = new Thread(() -> lifecycle.cleanupIfIdle(active::get, () -> {
            cleanupEntered.countDown();
            try {
                releaseCleanup.await(5, TimeUnit.SECONDS);
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
            }
        }));
        cleanupThread.start();
        assertTrue(cleanupEntered.await(5, TimeUnit.SECONDS));

        AtomicReference<Integer> result = new AtomicReference<>(-1);
        Thread startThread = new Thread(() -> {
            try {
                result.set(lifecycle.runSerializedStart(valid::get, () -> {
                    spawned.set(true);
                    return 300;
                }));
            } catch (Exception e) {
                throw new AssertionError(e);
            }
        });
        startThread.start();
        Thread.sleep(50);
        valid.set(false);
        releaseCleanup.countDown();

        cleanupThread.join(5000);
        startThread.join(5000);
        assertFalse(spawned.get());
        assertNull(result.get());
    }
}
