package com.example.tgtunnel;

import android.app.*;
import android.content.*;
import android.os.*;
import android.net.*;
import java.net.*;
import java.util.*;
import java.security.SecureRandom;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import mobile.Mobile;

public final class TunnelService extends VpnService {
    private static final String CHANNEL = "tunnel";
    static final String START="com.example.tgtunnel.START", STOP="com.example.tgtunnel.STOP", EXIT="com.example.tgtunnel.EXIT", SELECT="com.example.tgtunnel.SELECT", RESTORE="com.example.tgtunnel.RESTORE";
    private static final ExecutorService worker = Executors.newSingleThreadExecutor();
    static volatile String startupError = "";
    static volatile boolean stopping=false;
    private ParcelFileDescriptor tun;
    private String mode="telegram";
    private volatile boolean destroyed = false, busy=false;
    private final Handler ui=new Handler(Looper.getMainLooper());
    private String previous="";
    private final Runnable tick=new Runnable(){public void run(){if(destroyed)return;refresh();ui.postDelayed(this,1000);}};
    @Override public void onCreate(){
        super.onCreate();
        getSystemService(NotificationManager.class).createNotificationChannel(new NotificationChannel(CHANNEL,"TG Tunnel",NotificationManager.IMPORTANCE_LOW));
        ui.post(tick);
    }
    private PendingIntent command(String action,int request){
        return PendingIntent.getService(this,request,new Intent(this,TunnelService.class).setAction(action),PendingIntent.FLAG_IMMUTABLE|PendingIntent.FLAG_UPDATE_CURRENT);
    }
    private Notification notification(boolean running){
        PendingIntent open=PendingIntent.getActivity(this,0,new Intent(this,MainActivity.class).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),PendingIntent.FLAG_IMMUTABLE|PendingIntent.FLAG_UPDATE_CURRENT);
        return new Notification.Builder(this,CHANNEL).setContentTitle("TG Tunnel")
            .setContentText(busy?"Переключение…":running?("general".equals(mode)?"VPN запущен":"Прокси запущен"):"Служба приостановлена")
            .setSmallIcon(R.drawable.ic_tunnel_notification).setContentIntent(open).setOngoing(true).setOnlyAlertOnce(true)
            .addAction(new Notification.Action.Builder(running?R.drawable.ic_stop:R.drawable.ic_start,running?"Стоп":"Старт",command(running?STOP:START,running?2:3)).build())
            .addAction(new Notification.Action.Builder(R.drawable.ic_exit,"Выход",command(EXIT,4)).build()).build();
    }
    private void refresh(){
        boolean running=Mobile.running();String next=running+":"+busy;
        if(!next.equals(previous)){previous=next;getSystemService(NotificationManager.class).notify(1,notification(running));}
    }
    @Override public int onStartCommand(Intent intent,int flags,int startId){
        String action=intent==null?START:intent.getAction();
        if(EXIT.equals(action)){stopSelf();return START_NOT_STICKY;}
        startForeground(1,notification(Mobile.running()));
        previous="";startupError="";
        // Each command has explicit intent, not a race-prone toggle.
        busy=true;
        worker.execute(()->{
            if(destroyed)return;
            try{
                String chosen=getSharedPreferences("tunnel",MODE_PRIVATE).getString("mode","telegram");
                String profile=new java.io.File(getFilesDir(),"proxy-modes.json").getAbsolutePath();
                if(STOP.equals(action)){
                    if("general".equals(mode))closeVPN();
                    Mobile.pause();
                }else if(SELECT.equals(action)||RESTORE.equals(action)){
                    if(!chosen.equals(mode)&&"general".equals(mode))closeVPN();
                    Mobile.prepareMode(1443,0,secret(),false,chosen,profile);
                    mode=chosen;
                    if(RESTORE.equals(action))Mobile.restoreTelegram();
                }else{
                    if(!chosen.equals(mode)&&"general".equals(mode))closeVPN();
                    mode=chosen;
                    if("general".equals(mode)&&VpnService.prepare(this)!=null)throw new IllegalStateException("Откройте приложение и разрешите VPN");
                    Mobile.startMode(1443,0,secret(),false,mode,profile);
                    if("general".equals(mode)&&tun==null)openVPN();
                }
            }catch(Exception e){
                if("general".equals(mode)){closeVPN();Mobile.pause();}
                startupError=e.getMessage()==null?"Ошибка запуска":e.getMessage();
            }
            finally {ui.post(()->{if(!destroyed){busy=false;refresh();if(!startupError.isEmpty()&&Mobile.panelAddress().isEmpty())stopSelf(startId);}});}
        });
        return START_NOT_STICKY;
    }
    private String secret(){
        SharedPreferences prefs=getSharedPreferences("tunnel",MODE_PRIVATE);
        String existing=prefs.getString("secret","");
        if(existing.length()==32)return existing;
        byte[] random=new byte[16];new SecureRandom().nextBytes(random);
        StringBuilder builder=new StringBuilder(32);
        for(byte b:random)builder.append(String.format(java.util.Locale.ROOT,"%02x",b&0xff));
        String value=builder.toString();prefs.edit().putString("secret",value).commit();return value;
    }
    private void openVPN() throws Exception {
        Builder builder=new Builder().setSession("TG Tunnel").setMtu(1500)
            .addAddress("10.231.0.2",30).addRoute("0.0.0.0",0)
            .addAddress("fd82:7467:7475::2",64).addRoute("::",0)
            .addDisallowedApplication(getPackageName());
        ConnectivityManager cm=getSystemService(ConnectivityManager.class);
        LinkProperties properties=null;
        try{Network active=cm.getActiveNetwork();properties=active==null?null:cm.getLinkProperties(active);}catch(SecurityException ignored){}
        boolean dns=false;
        if(properties!=null)for(InetAddress ip:properties.getDnsServers()){builder.addDnsServer(ip);dns=true;}
        if(!dns)builder.addDnsServer("1.1.1.1");
        tun=builder.establish();
        if(tun==null)throw new IllegalStateException("Android не создал VPN");
        try{Mobile.startVPN(tun.getFd(),(source,sourcePort,destination,destinationPort)->{
            if(Build.VERSION.SDK_INT<29)return false;
            Set<String> selected=getSharedPreferences("tunnel",MODE_PRIVATE).getStringSet("apps",Collections.emptySet());
            if(selected.isEmpty())return false;
            try{
                int uid=cm.getConnectionOwnerUid(6,new InetSocketAddress(source,(int)sourcePort),new InetSocketAddress(destination,(int)destinationPort));
                String[] packages=getPackageManager().getPackagesForUid(uid);
                if(packages!=null)for(String pkg:packages)if(selected.contains(pkg))return true;
            }catch(Exception ignored){}
            return false;
        });}catch(Exception e){closeVPN();throw e;}
    }
    private void closeVPN(){
        Mobile.stopVPN();
        if(tun!=null){try{tun.close();}catch(Exception ignored){}tun=null;}
    }
    @Override public void onRevoke(){worker.execute(()->{if("general".equals(mode)){closeVPN();Mobile.pause();}ui.post(this::refresh);});}
    @Override public void onDestroy(){
        destroyed=true;stopping=true;ui.removeCallbacks(tick);
        worker.execute(()->{try{closeVPN();Mobile.stop();}finally{stopping=false;}});
        stopForeground(STOP_FOREGROUND_REMOVE);super.onDestroy();
    }
}
