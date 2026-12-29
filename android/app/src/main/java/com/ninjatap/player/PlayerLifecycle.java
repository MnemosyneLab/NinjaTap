package com.ninjatap.player;

import java.util.function.BooleanSupplier;

/**
 * Serializes post-upgrade orphan cleanup against player startup so an async
 * MY_PACKAGE_REPLACED cleanup can never race with and kill a freshly started player.
 */
final class PlayerLifecycle {
    private final Object lock = new Object();

    @FunctionalInterface
    interface CheckedSupplier<T> {
        T get() throws Exception;
    }

    boolean cleanupIfIdle(BooleanSupplier active, Runnable cleanup) {
        synchronized (lock) {
            if (active.getAsBoolean()) {
                return false;
            }
            cleanup.run();
            return true;
        }
    }

    <T> T runSerializedStart(BooleanSupplier stillValid, CheckedSupplier<T> start) throws Exception {
        synchronized (lock) {
            if (!stillValid.getAsBoolean()) {
                return null;
            }
            return start.get();
        }
    }
}
