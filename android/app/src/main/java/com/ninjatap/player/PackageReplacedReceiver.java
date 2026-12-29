package com.ninjatap.player;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.util.Log;

/**
 * Stops any orphaned root player left behind when the app is upgraded in place,
 * since Android kills the old process and closes its ScreenControlBridge socket.
 */
public final class PackageReplacedReceiver extends BroadcastReceiver {
    @Override
    public void onReceive(Context context, Intent intent) {
        if (intent == null || !Intent.ACTION_MY_PACKAGE_REPLACED.equals(intent.getAction())) {
            return;
        }
        PendingResult pending = goAsync();
        Thread cleanup = new Thread(() -> {
            try {
                ServerService.stopOrphanedPlayer();
            } catch (Exception error) {
                Log.w("NinjaTap", "Could not clean up previous player after package replace", error);
            } finally {
                pending.finish();
            }
        }, "ninjatap-upgrade-cleanup");
        cleanup.setDaemon(true);
        cleanup.start();
    }
}
