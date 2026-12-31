package com.example.tgtunnel;

import android.app.PendingIntent;
import android.content.Intent;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.service.quicksettings.Tile;
import android.service.quicksettings.TileService;

/** User-pinned entry in Quick Settings, independent of notification visibility. */
public final class LanNetTile extends TileService {
    private final Handler main = new Handler(Looper.getMainLooper());
    private String previous;
    private final Runnable update = new Runnable() {
        @Override public void run() {
            Tile tile = getQsTile();
            if (tile == null) return;
            boolean tg = TunnelService.telegramRunning(), vpn = TunnelService.vpnReady;
            String state = TunnelService.stopping ? "Остановка…" :
                    vpn && tg ? "VPN и TG" : vpn ? "VPN" : tg ? "TG" : "Выключено";
            if (!state.equals(previous)) {
                tile.setState(vpn || tg ? Tile.STATE_ACTIVE : Tile.STATE_INACTIVE);
                tile.setLabel("lanNet");
                if (Build.VERSION.SDK_INT >= 29) tile.setSubtitle(state);
                tile.setContentDescription("lanNet · " + state + ". Открыть управление");
                tile.updateTile();
                previous = state;
            }
            main.postDelayed(this, 1000);
        }
    };
    @Override public void onStartListening() {
        super.onStartListening();
        main.removeCallbacks(update);
        previous = null;
        update.run();
    }
    @Override public void onStopListening() {
        main.removeCallbacks(update);
        super.onStopListening();
    }
    @Override public void onDestroy() {
        main.removeCallbacks(update);
        super.onDestroy();
    }
    @Override public void onClick() {
        super.onClick();
        Intent panel = new Intent(this, MainActivity.class)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP | Intent.FLAG_ACTIVITY_SINGLE_TOP);
        if (Build.VERSION.SDK_INT >= 34) {
            startActivityAndCollapse(PendingIntent.getActivity(this, 18, panel,
                    PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT));
        } else {
            startActivityAndCollapse(panel);
        }
    }
}
