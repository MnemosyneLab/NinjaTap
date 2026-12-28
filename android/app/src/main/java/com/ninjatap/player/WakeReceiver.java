package com.ninjatap.player;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.util.Log;

/** Acknowledges delivery to the app process. Only the socket can signal bridge readiness. */
public final class WakeReceiver extends BroadcastReceiver {
    private static final String ACTION = "com.ninjatap.player.WAKE_BRIDGE";
    private static final int RECEIVED = 1;

    @Override
    public void onReceive(Context context, Intent intent) {
        if (intent == null || intent.getComponent() == null || !ACTION.equals(intent.getAction())
                || intent.getData() != null || intent.getType() != null
                || intent.getClipData() != null || intent.getExtras() != null) {
            return;
        }
        if (isOrderedBroadcast()) {
            setResultCode(RECEIVED);
        }
        Log.i("NinjaTap", "Screen bridge wake broadcast received");
    }
}
