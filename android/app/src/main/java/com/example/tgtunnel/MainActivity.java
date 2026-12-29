package com.example.tgtunnel;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import android.content.*;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.os.*;
import android.provider.Settings;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.HapticFeedbackConstants;
import android.content.pm.Signature;
import java.util.Arrays;
import java.util.HashSet;
import android.view.View;
import android.view.WindowInsets;
import android.webkit.*;
import android.widget.*;
import java.io.File;
import org.json.JSONObject;
import mobile.Mobile;

public final class MainActivity extends Activity {
    private static final int BG=0xff10141c, CARD=0xff181f2a, LINE=0xff303a49, TEXT=0xffecf0f8, MUTED=0xffa1adbf, ACCENT=0xffa2eacc, INK=0xff123628;
    private final Handler handler=new Handler(Looper.getMainLooper());
    private WebView web; private LinearLayout empty,root; private TextView status,updateInfo,serviceButton,emptyButton,updateButton; private String current="";
    private SharedPreferences prefs; private volatile String webUpdateStatus=""; private boolean visible=false,busy=false,starting=false; private long startedAt,lastCheck=0;
    private final Runnable tick=new Runnable(){@Override public void run(){
        String address=Mobile.panelAddress();boolean active=!address.isEmpty();
        if(!address.equals(current)){current=address;web.loadUrl(active?current:"about:blank");web.setVisibility(active?View.VISIBLE:View.GONE);empty.setVisibility(active?View.GONE:View.VISIBLE);}
        if(active||!TunnelService.startupError.isEmpty()||SystemClock.elapsedRealtime()-startedAt>15000)starting=false;
        status.setText(active?(Mobile.running()?"●  Прокси запущен":"○  Прокси приостановлен"):starting?"◌  Запуск…":TunnelService.startupError.isEmpty()?"○  Служба остановлена":TunnelService.startupError);
        boolean general=false;try{general="general".equals(new JSONObject(Mobile.status()).optString("mode"));}catch(Exception ignored){}status.setTextColor(active?(general?0xffd1b3f6:ACCENT):MUTED);serviceButton.setText(active?"Выйти из службы":starting?"Запуск…":"Запустить");serviceButton.setVisibility(active?View.VISIBLE:View.GONE);serviceButton.setEnabled(!starting);emptyButton.setEnabled(!starting);emptyButton.setText(starting?"Запуск…":"Запустить прокси");
        if(visible&&!busy&&SystemClock.elapsedRealtime()-lastCheck>30*60*1000L)check(false);
        handler.postDelayed(this,750);
    }};
    private int dp(float v){return Math.round(v*getResources().getDisplayMetrics().density);}
    private GradientDrawable shape(int color,int border,int rad){GradientDrawable d=new GradientDrawable();d.setColor(color);d.setCornerRadius(dp(rad));if(border!=0)d.setStroke(dp(1),border);return d;}
    private TextView text(String s,int size,int color,boolean bold){TextView v=new TextView(this);v.setText(s);v.setTextSize(size);v.setTextColor(color);if(bold)v.setTypeface(Typeface.DEFAULT,Typeface.BOLD);return v;}
    private TextView button(String s,boolean primary){TextView b=text(s,14,primary?INK:TEXT,true);b.setGravity(Gravity.CENTER);b.setPadding(dp(13),dp(11),dp(13),dp(11));b.setMinHeight(dp(44));b.setClickable(true);b.setFocusable(true);b.setBackground(shape(primary?ACCENT:CARD,primary?0:LINE,12));b.setOnTouchListener((v,e)->{if(v.isEnabled()){if(e.getActionMasked()==MotionEvent.ACTION_DOWN)haptic(v,true);else if(e.getActionMasked()==MotionEvent.ACTION_UP)haptic(v,false);}return false;});return b;}
    private void haptic(View view,boolean down){if(!visible||view==null)return;int type=down?HapticFeedbackConstants.VIRTUAL_KEY:Build.VERSION.SDK_INT>=27?HapticFeedbackConstants.VIRTUAL_KEY_RELEASE:HapticFeedbackConstants.CLOCK_TICK;view.performHapticFeedback(type);}
    private void modeHaptic(){if(!visible||Settings.System.getInt(getContentResolver(),Settings.System.HAPTIC_FEEDBACK_ENABLED,1)==0)return;Vibrator v=(Vibrator)getSystemService(VIBRATOR_SERVICE);if(v==null||!v.hasVibrator())return;try{if(Build.VERSION.SDK_INT>=26&&v.hasAmplitudeControl())v.vibrate(VibrationEffect.createWaveform(new long[]{0,22,25,30,30,23,20},new int[]{0,30,65,125,190,90,25},-1));else if(Build.VERSION.SDK_INT>=26)v.vibrate(VibrationEffect.createOneShot(65,VibrationEffect.DEFAULT_AMPLITUDE));}catch(Exception ignored){}}
    private final class NativeBridge {
        @JavascriptInterface public void modeChanged(){runOnUiThread(()->{try{String mode=new JSONObject(Mobile.status()).optString("mode");if("telegram".equals(mode)||"general".equals(mode)){getSharedPreferences("tunnel",MODE_PRIVATE).edit().putString("mode",mode).apply();modeHaptic();}}catch(Exception ignored){}});}
        @JavascriptInterface public void wifiSettings(){runOnUiThread(()->{try{startActivity(new Intent(Settings.ACTION_WIFI_SETTINGS));}catch(Exception ignored){}});}
        @JavascriptInterface public void haptic(boolean down){runOnUiThread(()->MainActivity.this.haptic(web,down));}
        @JavascriptInterface public String getChannel(){return channel();}
        @JavascriptInterface public boolean getDebug(){return prefs.getBoolean("debug",false);}
        @JavascriptInterface public void setDebug(boolean value){prefs.edit().putBoolean("debug",value).apply();}
        @JavascriptInterface public boolean getAuto(){return prefs.getBoolean("auto",false);}
        @JavascriptInterface public void setAuto(boolean value){prefs.edit().putBoolean("auto",value).apply();}
        @JavascriptInterface public String getUpdateStatus(){return webUpdateStatus;}
        @JavascriptInterface public void installCandidate(String selected,String latest){
            if(!"stable".equals(selected)&&!"prerelease".equals(selected))return;
            runOnUiThread(()->{if(!visible||busy)return;setChannel(selected);download(selected,latest,true);});
        }
        @JavascriptInterface public void setChannel(String value){if("stable".equals(value)||"prerelease".equals(value))prefs.edit().putString("channel",value).apply();}
        @JavascriptInterface public void openUpdate(String value){setChannel(value);runOnUiThread(()->check(true));}
        @JavascriptInterface public void copyLink(String value){runOnUiThread(()->{try{JSONObject state=new JSONObject(Mobile.status());String actual=state.optString("link");JSONObject general=state.optJSONObject("general");boolean permitted=value!=null&&(value.equals(actual)&&value.startsWith("tg://proxy?")||"general".equals(state.optString("mode"))&&general!=null&&(value.equals("127.0.0.1:"+general.optInt("port"))||value.equals("127.0.0.1:"+general.optInt("appPort"))));if(permitted){android.content.ClipboardManager c=(android.content.ClipboardManager)getSystemService(CLIPBOARD_SERVICE);c.setPrimaryClip(ClipData.newPlainText("TG Tunnel",value));}}catch(Exception ignored){}});}
    }
    private LinearLayout.LayoutParams lp(int w,int h){return new LinearLayout.LayoutParams(w,h);}
    private void toggle(){if(!Mobile.panelAddress().isEmpty()){stopService(new Intent(this,TunnelService.class));return;}if(starting)return;SharedPreferences modePrefs=getSharedPreferences("tunnel",MODE_PRIVATE);if(!modePrefs.contains("mode")){new AlertDialog.Builder(this).setTitle("Выберите режим").setItems(new String[]{"TG прокси — Telegram","Общий прокси — HTTP/HTTPS"},(d,i)->{String mode=i==0?"telegram":"general";modePrefs.edit().putString("mode",mode).apply();modeHaptic();toggle();}).setNegativeButton("Отмена",null).show();return;}starting=true;startedAt=SystemClock.elapsedRealtime();if(Build.VERSION.SDK_INT>=33&&checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)!=PackageManager.PERMISSION_GRANTED)requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS},1);try{startForegroundService(new Intent(this,TunnelService.class));}catch(Exception e){starting=false;Toast.makeText(this,e.getMessage(),Toast.LENGTH_LONG).show();}}
    @Override public void onCreate(Bundle state){super.onCreate(state);prefs=getSharedPreferences("updates",MODE_PRIVATE);getWindow().setStatusBarColor(BG);getWindow().setNavigationBarColor(BG);root=new LinearLayout(this);root.setOrientation(LinearLayout.VERTICAL);root.setBackgroundColor(BG);
        // Respect system bars on Android 15 (edge-to-edge) without obscuring controls.
        if(Build.VERSION.SDK_INT>=35)root.setOnApplyWindowInsetsListener((v,i)->{android.graphics.Insets a=i.getInsets(WindowInsets.Type.systemBars()|WindowInsets.Type.displayCutout());v.setPadding(a.left,a.top,a.right,a.bottom);return i;});
        LinearLayout header=new LinearLayout(this);header.setGravity(Gravity.CENTER_VERTICAL);header.setPadding(dp(16),dp(11),dp(16),dp(10));ImageView icon=new ImageView(this);icon.setImageResource(R.drawable.ic_tunnel);header.addView(icon,lp(dp(44),dp(44)));
        LinearLayout branding=new LinearLayout(this);branding.setOrientation(LinearLayout.VERTICAL);branding.setPadding(dp(11),0,0,0);branding.addView(text("TG Tunnel",19,TEXT,true));status=text("○  Служба остановлена",12,MUTED,false);branding.addView(status);header.addView(branding,new LinearLayout.LayoutParams(0,-2,1));updateButton=button("Обновления",false);header.addView(updateButton,lp(-2,-2));updateButton.setOnClickListener(v->{if(!current.isEmpty())web.evaluateJavascript("window.openTGSettings('updates')",null);else updateSettings();});root.addView(header);
        LinearLayout bar=new LinearLayout(this);bar.setGravity(Gravity.CENTER_VERTICAL);bar.setPadding(dp(16),0,dp(16),dp(10));serviceButton=button("Запустить",true);bar.addView(serviceButton,new LinearLayout.LayoutParams(0,-2,1));TextView spacer=text("",12,MUTED,false);bar.addView(spacer,lp(dp(10),1));updateInfo=text(Mobile.currentVersion(),12,MUTED,false);updateInfo.setGravity(Gravity.END|Gravity.CENTER_VERTICAL);bar.addView(updateInfo,new LinearLayout.LayoutParams(0,-2,1));root.addView(bar);serviceButton.setVisibility(View.GONE);serviceButton.setOnClickListener(v->toggle());
        empty=new LinearLayout(this);empty.setOrientation(LinearLayout.VERTICAL);empty.setGravity(Gravity.CENTER);empty.setPadding(dp(30),dp(24),dp(30),dp(24));ImageView big=new ImageView(this);big.setImageResource(R.drawable.ic_tunnel);empty.addView(big,lp(dp(112),dp(112)));TextView title=text("Подключение Telegram",24,TEXT,true);title.setGravity(Gravity.CENTER);LinearLayout.LayoutParams tp=lp(-1,-2);tp.topMargin=dp(22);empty.addView(title,tp);TextView desc=text("Запустите локальный прокси. Панель подключения и статистика появятся здесь.",15,MUTED,false);desc.setGravity(Gravity.CENTER);LinearLayout.LayoutParams dd=lp(-1,-2);dd.topMargin=dp(8);empty.addView(desc,dd);emptyButton=button("Запустить прокси",true);LinearLayout.LayoutParams ep=lp(-1,-2);ep.topMargin=dp(24);empty.addView(emptyButton,ep);emptyButton.setOnClickListener(v->toggle());root.addView(empty,new LinearLayout.LayoutParams(-1,0,1));
        web=new WebView(this);web.setBackgroundColor(BG);web.setVisibility(View.GONE);web.getSettings().setJavaScriptEnabled(true);web.getSettings().setAllowFileAccess(false);web.getSettings().setAllowContentAccess(false);web.getSettings().setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);web.setLongClickable(false);web.setOnLongClickListener(v->true);web.addJavascriptInterface(new NativeBridge(),"TGNative");
        web.setWebViewClient(new WebViewClient(){@Override public boolean shouldOverrideUrlLoading(WebView v,WebResourceRequest req){Uri uri=req.getUrl();if(req.isForMainFrame()&&isRelease(uri)){openExternal(uri);return true;}if(req.isForMainFrame()&&"tg".equals(uri.getScheme())&&"proxy".equals(uri.getHost())){try{startActivity(new Intent(Intent.ACTION_VIEW,uri));}catch(ActivityNotFoundException e){Toast.makeText(MainActivity.this,"Telegram не установлен",Toast.LENGTH_SHORT).show();}return true;}return current.isEmpty()||!uri.toString().startsWith(current);}});
        root.addView(web,new LinearLayout.LayoutParams(-1,0,1));setContentView(root);
    }
    private String channel(){return prefs.getString("channel",Mobile.defaultChannel());}
    private void updateSettings(){LinearLayout content=new LinearLayout(this);content.setOrientation(LinearLayout.VERTICAL);content.setPadding(dp(22),dp(12),dp(22),dp(8));content.addView(text("Канал обновлений",15,TEXT,true));RadioGroup group=new RadioGroup(this);RadioButton stable=new RadioButton(this);stable.setText("Релизы — стабильные версии");stable.setId(View.generateViewId());RadioButton preview=new RadioButton(this);preview.setText("Все версии — релизы и пререлизы");preview.setId(View.generateViewId());group.addView(stable);group.addView(preview);group.check(channel().equals("stable")?stable.getId():preview.getId());content.addView(group);Switch automatic=new Switch(this);automatic.setText("Автоматически скачивать обновления");automatic.setChecked(prefs.getBoolean("auto",false));content.addView(automatic);TextView note=text("Android всегда запрашивает подтверждение установки. Понижение версии автоматически не выполняется.",13,MUTED,false);content.addView(note);new AlertDialog.Builder(this).setTitle("Обновления").setView(content).setNegativeButton("Закрыть",null).setPositiveButton("Проверить",(d,w)->{prefs.edit().putString("channel",group.getCheckedRadioButtonId()==stable.getId()?"stable":"prerelease").putBoolean("auto",automatic.isChecked()).apply();check(true);}).setNeutralButton("Сохранить",(d,w)->{prefs.edit().putString("channel",group.getCheckedRadioButtonId()==stable.getId()?"stable":"prerelease").putBoolean("auto",automatic.isChecked()).apply();check(false);}).show();}
    private void check(boolean manual){if(busy)return;busy=true;lastCheck=SystemClock.elapsedRealtime();updateInfo.setText("Проверка…");String selected=channel();new Thread(()->{try{JSONObject result=new JSONObject(Mobile.checkChannel(selected));runOnUiThread(()->{if(isDestroyed())return;busy=false;String latest=result.optString("latest");boolean available=result.optBoolean("available");updateInfo.setText(available?"Доступна "+latest:Mobile.currentVersion());if(!visible||!selected.equals(channel()))return;if(available&&!result.optString("download").isEmpty()&&!manual&&prefs.getBoolean("auto",false)&&!latest.equals(prefs.getString("offered",""))){download(selected,latest);return;}if(manual){AlertDialog.Builder dialog=new AlertDialog.Builder(this).setTitle("Обновления").setMessage(latest.isEmpty()?"В этом канале пока нет публикаций":available?"Доступна "+latest+"\nУстановлена "+Mobile.currentVersion():"Новых версий нет. Последняя: "+latest).setNegativeButton("Закрыть",null);if(available&&!result.optString("download").isEmpty())dialog.setPositiveButton("Установить",(d,w)->download(selected,latest));else if(!latest.isEmpty()&&!latest.equals(Mobile.currentVersion()))dialog.setPositiveButton("Открыть релиз",(d,w)->openExternal(Uri.parse(result.optString("url"))));dialog.show();}});}catch(Exception e){runOnUiThread(()->{if(isDestroyed())return;busy=false;updateInfo.setText(Mobile.currentVersion());if(manual)Toast.makeText(this,"Не удалось проверить обновления",Toast.LENGTH_LONG).show();});}},"update-check").start();}
    private String pendingVersion=""; private void download(String selected,String latest){download(selected,latest,false);} private void download(String selected,String latest,boolean candidate){if(busy)return;busy=true;webUpdateStatus="Загрузка и проверка APK…";updateInfo.setText("Загрузка…");new Thread(()->{try{File stage=new File(candidate?Mobile.downloadCandidate(selected,getCacheDir().getAbsolutePath(),latest):Mobile.downloadUpdate(selected,getCacheDir().getAbsolutePath(),latest));File dest=new File(getCacheDir(),"verified-update.apk");if(!stage.renameTo(dest)){stage.delete();throw new IllegalStateException("Не удалось сохранить APK");}validateUpdate(dest);runOnUiThread(()->{if(isDestroyed())return;busy=false;pendingVersion=latest;webUpdateStatus="Подпись, пакет и versionCode совместимы: "+latest;updateInfo.setText("Готово: "+latest);if(visible)install();});}catch(Exception e){runOnUiThread(()->{if(isDestroyed())return;busy=false;webUpdateStatus=e.getMessage()==null?"Ошибка проверки APK":e.getMessage();updateInfo.setText("APK несовместим или недоступен");if(current.isEmpty())Toast.makeText(this,webUpdateStatus,Toast.LENGTH_LONG).show();});}},"update-download").start();}
    private long versionCode(PackageInfo p){return Build.VERSION.SDK_INT>=28?p.getLongVersionCode():p.versionCode;}
    private Signature[] signatures(PackageInfo p){return Build.VERSION.SDK_INT>=28?(p.signingInfo==null?null:p.signingInfo.getApkContentsSigners()):p.signatures;}
    private void validateUpdate(File apk) throws Exception {
        int flags=Build.VERSION.SDK_INT>=28?PackageManager.GET_SIGNING_CERTIFICATES:PackageManager.GET_SIGNATURES;
        PackageInfo archive=getPackageManager().getPackageArchiveInfo(apk.getAbsolutePath(),flags);
        PackageInfo installed=getPackageManager().getPackageInfo(getPackageName(),flags);
        if(archive==null||!getPackageName().equals(archive.packageName)){apk.delete();throw new IllegalStateException("APK другого приложения");}
        Signature[] a=signatures(archive),b=signatures(installed);
        if(a==null||b==null||a.length==0||!new HashSet<>(Arrays.asList(a)).equals(new HashSet<>(Arrays.asList(b)))){apk.delete();throw new IllegalStateException("Подписи APK не совпадают. Обновление поверх этой версии невозможно. Нужен прежний ключ подписи.");}
        if(versionCode(archive)<=versionCode(installed)){apk.delete();throw new IllegalStateException("Android не разрешает откат без удаления: versionCode APK "+versionCode(archive)+", установлен "+versionCode(installed)+". Нужна сборка с более высоким versionCode и прежней подписью.");}
    }
    private boolean waitingPermission=false; private void install(){if(!getPackageManager().canRequestPackageInstalls()){waitingPermission=true;new AlertDialog.Builder(this).setTitle("Разрешение установки").setMessage("Разрешите установку обновлений TG Tunnel из этого приложения в настройках Android.").setNegativeButton("Отмена",(d,w)->{waitingPermission=false;pendingVersion="";}).setPositiveButton("Настройки",(d,w)->{try{startActivity(new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,Uri.parse("package:"+getPackageName())));}catch(Exception e){waitingPermission=false;}}).show();return;}Uri uri=Uri.parse("content://"+getPackageName()+".updates/update.apk");Intent i=new Intent(Intent.ACTION_VIEW).setDataAndType(uri,"application/vnd.android.package-archive").addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);try{startActivity(i);prefs.edit().putString("offered",pendingVersion).apply();pendingVersion="";waitingPermission=false;}catch(Exception e){Toast.makeText(this,"Не удалось открыть установщик",Toast.LENGTH_LONG).show();}}
    private boolean isRelease(Uri uri){return "https".equals(uri.getScheme())&&"github.com".equals(uri.getHost())&&uri.getPort()==-1&&uri.getUserInfo()==null&&("/isamo09/tg-tunnel/releases".equals(uri.getPath())||(uri.getPath()!=null&&uri.getPath().startsWith("/isamo09/tg-tunnel/releases/")));}
    private void openExternal(Uri uri){if(!isRelease(uri))return;try{startActivity(new Intent(Intent.ACTION_VIEW,uri));}catch(ActivityNotFoundException e){Toast.makeText(this,"Браузер не найден",Toast.LENGTH_SHORT).show();}}
    @Override public void onStart(){super.onStart();visible=true;handler.post(tick);if(lastCheck==0)check(false);}
    @Override public void onResume(){super.onResume();if(waitingPermission&&getPackageManager().canRequestPackageInstalls()){waitingPermission=false;install();}else if(!pendingVersion.isEmpty()&&!waitingPermission)install();}
    @Override public void onStop(){visible=false;handler.removeCallbacks(tick);super.onStop();}
    @Override public void onDestroy(){web.removeJavascriptInterface("TGNative");web.destroy();super.onDestroy();}
}
