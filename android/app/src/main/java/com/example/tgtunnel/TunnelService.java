package com.example.tgtunnel;

import android.app.*;
import android.content.*;
import android.os.*;
import java.security.SecureRandom;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import mobile.Mobile;

// Reference Android wrapper. Android build and device execution are not verified.
public final class TunnelService extends Service {
    private static final String CHANNEL = "tunnel";
    private static final ExecutorService worker = Executors.newSingleThreadExecutor();
    static volatile String startupError = "";
    private volatile boolean destroyed = false;

    @Override public int onStartCommand(Intent intent, int flags, int startId) {
        NotificationManager manager = getSystemService(NotificationManager.class);
        manager.createNotificationChannel(new NotificationChannel(CHANNEL,"TG Tunnel",NotificationManager.IMPORTANCE_LOW));
        PendingIntent open = PendingIntent.getActivity(this,0,new Intent(this,MainActivity.class),
                PendingIntent.FLAG_IMMUTABLE|PendingIntent.FLAG_UPDATE_CURRENT);
        Notification notification = new Notification.Builder(this, CHANNEL)
                .setContentTitle("TG Tunnel")
                .setContentText("Локальная служба прокси")
                .setSmallIcon(android.R.drawable.stat_sys_upload)
                .setContentIntent(open).setOngoing(true).build();
        startForeground(1,notification);
        startupError = "";
        worker.execute(() -> {
            if (destroyed) return;
            try {
                Mobile.start(1443, 0, secret(), false);
            } catch (Exception e) {
                startupError = e.getMessage() == null ? "Ошибка запуска" : e.getMessage();
                stopSelf(startId);
            }
        });
        return START_NOT_STICKY;
    }

    private String secret() {
        android.content.SharedPreferences prefs = getSharedPreferences("tunnel",MODE_PRIVATE);
        String existing = prefs.getString("secret", "");
        if (existing.length() == 32) return existing;
        byte[] random = new byte[16]; new SecureRandom().nextBytes(random);
        StringBuilder builder = new StringBuilder(32);
        for (byte b : random) builder.append(String.format(java.util.Locale.ROOT,"%02x",b & 0xff));
        String value = builder.toString();
        prefs.edit().putString("secret",value).commit();
        return value;
    }

    @Override public void onDestroy() {
        destroyed = true;
        worker.execute(Mobile::stop);
        stopForeground(STOP_FOREGROUND_REMOVE);
        super.onDestroy();
    }
    @Override public IBinder onBind(Intent intent) { return null; }
}
