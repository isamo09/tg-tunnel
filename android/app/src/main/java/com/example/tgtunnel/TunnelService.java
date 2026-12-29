package com.example.tgtunnel;

import android.app.*;
import android.content.*;
import android.os.*;
import java.security.SecureRandom;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import mobile.Mobile;

public final class TunnelService extends Service {
    private static final String CHANNEL = "tunnel";
    static final String START="com.example.tgtunnel.START", STOP="com.example.tgtunnel.STOP", EXIT="com.example.tgtunnel.EXIT";
    private static final ExecutorService worker = Executors.newSingleThreadExecutor();
    static volatile String startupError = "";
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
            .setContentText(busy?"Переключение…":running?"Прокси запущен":"Прокси приостановлен")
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
                if(STOP.equals(action)){Mobile.pause();}
                else{Mobile.startMode(1443,0,secret(),false,getSharedPreferences("tunnel",MODE_PRIVATE).getString("mode","telegram"),new java.io.File(getFilesDir(),"proxy-modes.json").getAbsolutePath());}
            }catch(Exception e){startupError=e.getMessage()==null?"Ошибка запуска":e.getMessage();}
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
    @Override public void onDestroy(){
        destroyed=true;ui.removeCallbacks(tick);worker.execute(Mobile::stop);stopForeground(STOP_FOREGROUND_REMOVE);super.onDestroy();
    }
    @Override public IBinder onBind(Intent intent){return null;}
}
