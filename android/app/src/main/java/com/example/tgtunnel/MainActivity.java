package com.example.tgtunnel;

import android.Manifest;
import android.app.Activity;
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
        root.addView(web,new LinearLayout.LayoutParams(-1,0,1));setContentView(root);
        start.setOnClickListener(v -> {
            if (Build.VERSION.SDK_INT>=33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)!=PackageManager.PERMISSION_GRANTED)
                requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS},1);
            startForegroundService(new Intent(this,TunnelService.class));
        });
        stop.setOnClickListener(v -> stopService(new Intent(this,TunnelService.class)));
    }
    @Override public void onStart() { super.onStart();handler.post(tick); }
    @Override public void onStop() { handler.removeCallbacks(tick);super.onStop(); }
    @Override public void onDestroy() { web.destroy();super.onDestroy(); }
}
