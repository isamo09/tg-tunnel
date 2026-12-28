package com.example.tgtunnel;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import org.json.JSONObject;
import android.content.*;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.os.*;
import android.webkit.*;
import android.widget.*;
import mobile.Mobile;

// Reference Android wrapper. Native buttons control the foreground service;
// inside the loopback web panel, the power button controls only the proxy.
public final class MainActivity extends Activity {
    private final Handler handler = new Handler(Looper.getMainLooper());
    private WebView web;
    private TextView status;
    private String current = "";
    private final Runnable tick = new Runnable() {
        @Override public void run() {
            String address = Mobile.panelAddress();
            if (!address.equals(current)) {
                current = address;
                web.loadUrl(current.isEmpty() ? "about:blank" : current);
            }
            status.setText(current.isEmpty() ?
                (TunnelService.startupError.isEmpty() ? "Служба остановлена или запускается" : TunnelService.startupError)
                : "Служба запущена");
            handler.postDelayed(this, 750);
        }
    };
    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        LinearLayout controls = new LinearLayout(this);
        Button start = new Button(this);start.setText("Запустить службу");
        Button stop = new Button(this);stop.setText("Остановить");
        controls.addView(start,new LinearLayout.LayoutParams(0,-2,1));
        controls.addView(stop,new LinearLayout.LayoutParams(0,-2,1));
        status = new TextView(this);status.setPadding(16,8,16,8);
        web = new WebView(this);
        web.getSettings().setJavaScriptEnabled(true);
        web.getSettings().setAllowFileAccess(false);
        web.getSettings().setAllowContentAccess(false);
        web.getSettings().setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        web.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest req) {
                Uri uri=req.getUrl();
                if (req.isForMainFrame() && isRelease(uri)) { openExternal(uri); return true; }
                if (req.isForMainFrame() && "tg".equals(uri.getScheme()) && "proxy".equals(uri.getHost())) {
                    try {startActivity(new Intent(Intent.ACTION_VIEW,uri));}
                    catch (ActivityNotFoundException e) {
                        Toast.makeText(MainActivity.this,"Telegram не установлен",Toast.LENGTH_SHORT).show();
                    }
                    return true;
                }
                return current.isEmpty() || !uri.toString().startsWith(current);
            }
        });
        root.addView(controls);root.addView(status);
        Button update = new Button(this);update.setText("Проверить обновления");root.addView(update);
        update.setOnClickListener(v -> {
            update.setEnabled(false);
            new Thread(() -> {
                try {
                    JSONObject result = new JSONObject(Mobile.checkUpdates());
                    runOnUiThread(() -> {
                        if (isDestroyed()) return;
                        update.setEnabled(true);
                        boolean available=result.optBoolean("available");
                        String link=result.optString("download",result.optString("url"));
                        AlertDialog.Builder dialog=new AlertDialog.Builder(this).setTitle("Обновления")
                            .setMessage(available ? "Доступна " + result.optString("latest") + " (установлена " + result.optString("current") + ")" : "Установлена актуальная версия: " + result.optString("current"))
                            .setNegativeButton("Закрыть",null);
                        if (available) dialog.setPositiveButton("Открыть",(d,w)->openExternal(Uri.parse(link)));
                        dialog.show();
                    });
                } catch (Exception e) { runOnUiThread(() -> { if (!isDestroyed()) {update.setEnabled(true);Toast.makeText(this,"Не удалось проверить обновления",Toast.LENGTH_LONG).show();} }); }
            },"update-check").start();
        });
        root.addView(web,new LinearLayout.LayoutParams(-1,0,1));setContentView(root);
        start.setOnClickListener(v -> {
            if (Build.VERSION.SDK_INT>=33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)!=PackageManager.PERMISSION_GRANTED)
                requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS},1);
            startForegroundService(new Intent(this,TunnelService.class));
        });
        stop.setOnClickListener(v -> stopService(new Intent(this,TunnelService.class)));
    }
    private boolean isRelease(Uri uri) {
        return "https".equals(uri.getScheme()) && "github.com".equals(uri.getHost()) && uri.getPort()==-1 && uri.getUserInfo()==null && ("/isamo09/tg-tunnel/releases".equals(uri.getPath()) || (uri.getPath()!=null && uri.getPath().startsWith("/isamo09/tg-tunnel/releases/")));
    }
    private void openExternal(Uri uri) {
        if (!isRelease(uri)) return;
        try {startActivity(new Intent(Intent.ACTION_VIEW,uri));} catch (ActivityNotFoundException e) {Toast.makeText(this,"Браузер не найден",Toast.LENGTH_SHORT).show();}
    }
    @Override public void onStart() { super.onStart();handler.post(tick); }
    @Override public void onStop() { handler.removeCallbacks(tick);super.onStop(); }
    @Override public void onDestroy() { web.destroy();super.onDestroy(); }
}
