package com.example.tgtunnel;

import android.app.*;
import android.content.*;
import android.os.*;
import android.net.*;
import android.widget.RemoteViews;
import java.net.*;
import java.util.*;
import java.security.SecureRandom;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import mobile.Mobile;

public final class TunnelService extends VpnService {
    private static final String CHANNEL = "tunnel";
    static final String START="com.example.tgtunnel.START", STOP="com.example.tgtunnel.STOP", EXIT="com.example.tgtunnel.EXIT", SELECT="com.example.tgtunnel.SELECT", RESTORE="com.example.tgtunnel.RESTORE";
    static final String START_TG="com.example.tgtunnel.START_TG",STOP_TG="com.example.tgtunnel.STOP_TG",START_VPN="com.example.tgtunnel.START_VPN",STOP_VPN="com.example.tgtunnel.STOP_VPN",REQUEST_VPN="com.example.tgtunnel.REQUEST_VPN";
    static volatile boolean vpnReady=false;
    private static final ExecutorService worker = Executors.newSingleThreadExecutor();
    private static final ExecutorService statusWorker=Executors.newSingleThreadExecutor();
    private final java.util.concurrent.atomic.AtomicBoolean polling=new java.util.concurrent.atomic.AtomicBoolean();
    private static volatile boolean tgReady=false;
    static volatile String panelURL="",statusJSON="{}",packetCounts="0 / 0";
    static volatile boolean transition=false;
    static volatile String startupError = "";
    static volatile boolean stopping=false;
    private volatile ParcelFileDescriptor tun;
    private volatile String mode="telegram";
    private int pending=0;
    private volatile boolean destroyed = false, busy=false;
    private final Handler ui=new Handler(Looper.getMainLooper());
    private String previous="";
    private final Runnable tick=new Runnable(){public void run(){if(destroyed)return;pollStatus();refresh();ui.postDelayed(this,750);}};
    // Listen only for this live service instance. Dismissal must never start
    // a service, change the selected mode or reconnect a stopped tunnel.
    private final String dismissed="com.example.tgtunnel.PANEL_DISMISSED."+UUID.randomUUID();
    private final BroadcastReceiver panelReceiver=new BroadcastReceiver(){
        @Override public void onReceive(Context context,Intent intent){
            if(!dismissed.equals(intent.getAction()))return;
            ui.post(()->{
                if(destroyed||stopping||shutdownQueued||!richNotification())return;
                NotificationManager manager=getSystemService(NotificationManager.class);
                if(!manager.areNotificationsEnabled())return;
                NotificationChannel channel=manager.getNotificationChannel(CHANNEL);
                if(channel==null||channel.getImportance()==NotificationManager.IMPORTANCE_NONE)return;
                previous="";
                refresh();
            });
        }
    };
    @Override public void onCreate(){
        super.onCreate();
        getSystemService(NotificationManager.class).createNotificationChannel(new NotificationChannel(CHANNEL,"lanNet",NotificationManager.IMPORTANCE_LOW));
        IntentFilter filter=new IntentFilter(dismissed);
        if(Build.VERSION.SDK_INT>=33)registerReceiver(panelReceiver,filter,Context.RECEIVER_NOT_EXPORTED);
        else registerReceiver(panelReceiver,filter);
        ui.post(tick);
    }
    private PendingIntent command(String action,int request){
        return PendingIntent.getService(this,request,new Intent(this,TunnelService.class).setAction(action),PendingIntent.FLAG_IMMUTABLE|PendingIntent.FLAG_UPDATE_CURRENT);
    }
    static boolean telegramRunning(){return tgReady;}
    private void pollStatus(){
        if(stopping||destroyed||!polling.compareAndSet(false,true))return;
        statusWorker.execute(()->{
            try{
                String address=Mobile.panelAddress(),json=Mobile.status();
                org.json.JSONObject t=new org.json.JSONObject(json).optJSONObject("telegram");
                boolean tg=t!=null&&t.optBoolean("running");
                String failure=vpnReady?Mobile.vpnHealth():"";String packets=vpnReady?Mobile.vpnPackets():"0 / 0";
                ui.post(()->{
                    if(destroyed||stopping||shutdownQueued)return;
                    panelURL=address;statusJSON=json;tgReady=tg;packetCounts=packets;
                    if(!failure.isEmpty()&&vpnReady&&!transition){
                        startupError=failure;vpnReady=false;
                        worker.execute(()->{try{closeVPN();Mobile.stopProxyMode("general");}catch(Exception ignored){}});
                    }
                    refresh();
                });
            }catch(Exception ignored){}finally{polling.set(false);}
        });
    }
    private PendingIntent vpnStartIntent(){
        if(VpnService.prepare(this)==null)return command(START_VPN,6);
        Intent open=new Intent(this,MainActivity.class).setAction(REQUEST_VPN).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP|Intent.FLAG_ACTIVITY_CLEAR_TOP);
        return PendingIntent.getActivity(this,7,open,PendingIntent.FLAG_IMMUTABLE|PendingIntent.FLAG_UPDATE_CURRENT);
    }
    private boolean richNotification(){return getSharedPreferences("tunnel",MODE_PRIVATE).getBoolean("rich_notification",true);}
    private Notification notification(){
        boolean tg=telegramRunning(),vpn=vpnReady;
        PendingIntent open=PendingIntent.getActivity(this,0,new Intent(this,MainActivity.class).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),PendingIntent.FLAG_IMMUTABLE|PendingIntent.FLAG_UPDATE_CURRENT);
        final int green=0xffa2eacc,purple=0xffd1b3f6,muted=0xffa1adbf;
        String tgStatus=(tg?"● ":"○ ")+"TG · "+(tg?"вкл.":"выкл.");
        String vpnStatus=(vpn?"● ":"○ ")+"VPN · "+(vpn?"вкл.":"выкл.");
        String status=tgStatus+"  •  "+vpnStatus;
        String summary=busy?"Переключение…":!startupError.isEmpty()?"Ошибка · откройте приложение":tg||vpn?"Локальные службы работают":"Службы остановлены";
        if(!richNotification()){
            return serviceNotification().setContentTitle("lanNet").setContentText(status)
                .setCategory(Notification.CATEGORY_SERVICE).setVisibility(Notification.VISIBILITY_PRIVATE)
                .setSmallIcon(R.drawable.ic_tunnel_notification).setContentIntent(open).setOngoing(true)
                .setOnlyAlertOnce(true).setShowWhen(false).build();
        }
        RemoteViews compact=new RemoteViews(getPackageName(),R.layout.notification_tunnel_compact);
        RemoteViews expanded=new RemoteViews(getPackageName(),R.layout.notification_tunnel_expanded);
        for(RemoteViews view:new RemoteViews[]{compact,expanded}){
            view.setTextViewText(R.id.notif_tg,tgStatus);
            view.setTextColor(R.id.notif_tg,tg?green:muted);
            view.setTextViewText(R.id.notif_vpn,vpnStatus);
            view.setTextColor(R.id.notif_vpn,vpn?purple:muted);
        }
        expanded.setTextViewText(R.id.notif_summary,summary);
        expanded.setTextViewText(R.id.notif_tg_action,busy?"…":tg?"Стоп":"Старт");
        expanded.setTextViewText(R.id.notif_vpn_action,busy?"…":vpn?"Стоп":"Старт");
        expanded.setTextColor(R.id.notif_tg_action,busy?muted:green);
        expanded.setTextColor(R.id.notif_vpn_action,busy?muted:purple);
        expanded.setOnClickPendingIntent(R.id.notif_exit,command(EXIT,4));
        if(!busy){
            expanded.setOnClickPendingIntent(R.id.notif_tg_action,command(tg?STOP_TG:START_TG,tg?2:3));
            expanded.setOnClickPendingIntent(R.id.notif_vpn_action,vpn?command(STOP_VPN,5):vpnStartIntent());
        }
        return serviceNotification().setContentTitle("lanNet")
            .setContentText(status).setSubText(busy?"Переключение…":null)
            .setStyle(new Notification.DecoratedCustomViewStyle())
            .setDeleteIntent(PendingIntent.getBroadcast(this,21,new Intent(dismissed).setPackage(getPackageName()),PendingIntent.FLAG_IMMUTABLE))
            .setCustomContentView(compact).setCustomBigContentView(expanded)
            .setColor(vpn?purple:tg?green:muted).setShowWhen(false)
            .setCategory(Notification.CATEGORY_SERVICE).setVisibility(Notification.VISIBILITY_PRIVATE)
            .setSmallIcon(R.drawable.ic_tunnel_notification).setContentIntent(open).setOngoing(true).setOnlyAlertOnce(true).build();
    }
    private Notification.Builder serviceNotification(){
        Notification.Builder builder=new Notification.Builder(this,CHANNEL);
        if(Build.VERSION.SDK_INT>=31){
            builder.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE);
        }
        return builder;
    }
    private Notification foregroundPanel(){
        Notification n=notification();
        n.flags |= Notification.FLAG_NO_CLEAR | Notification.FLAG_ONGOING_EVENT;
        return n;
    }
    private void refresh(){
        if(destroyed||stopping||shutdownQueued)return;
        String next=telegramRunning()+":"+vpnReady+":"+busy+":"+startupError+":"+richNotification();
        NotificationManager manager=getSystemService(NotificationManager.class);
        if(next.equals(previous))return;
        try{manager.notify(1,foregroundPanel());previous=next;}
        catch(SecurityException denied){previous=next;}
    }
    @Override public int onStartCommand(Intent intent,int flags,int startId){
        String action=intent==null?START:intent.getAction();
        final String requestedMode=getSharedPreferences("tunnel",MODE_PRIVATE).getString("mode","telegram");
        if(EXIT.equals(action)){
            shutdown(true);return START_NOT_STICKY;
        }
        if(stopping||shutdownQueued)return START_NOT_STICKY;
        pending++;busy=true;transition=true;previous="";startupError="";
        startForeground(1,foregroundPanel());
        worker.execute(()->{
            if(destroyed||stopping||shutdownQueued)return;
            String target="";
            try{
                String chosen=requestedMode;
                String profile=new java.io.File(getFilesDir(),"proxy-modes.json").getAbsolutePath();
                boolean select=SELECT.equals(action)||RESTORE.equals(action);
                boolean stop=stopCommand(action);
                target=START_TG.equals(action)||STOP_TG.equals(action)?"telegram":START_VPN.equals(action)||STOP_VPN.equals(action)?"general":chosen;
                if(stop){
                    try{if("general".equals(target))closeVPN();}
                    finally{Mobile.stopProxyMode(target);}
                    return;
                }
                // Only an actual change of the selected profile closes the old general mode.
                if(select&&!chosen.equals(mode)&&"telegram".equals(chosen)&&vpnReady&&!Mobile.keepGeneral(profile)){try{closeVPN();}finally{Mobile.stopProxyMode("general");}}
                Mobile.prepareMode(1443,0,secret(),false,chosen,profile);
                mode=chosen;
                if(select){if(RESTORE.equals(action)){
                    if(Mobile.wantGeneral(profile)&&VpnService.prepare(this)==null){
                        try{Mobile.startProxyMode("general");if(tun==null&&!stopping)openVPN();}
                        catch(Exception e){closeVPN();try{Mobile.stopProxyMode("general");}catch(Exception ignored){}startupError=e.getMessage();}
                    }
                    Mobile.restoreTelegram();
                }}
                else{
                    if("general".equals(target)&&VpnService.prepare(this)!=null)throw new IllegalStateException("Откройте приложение и разрешите VPN");
                    Mobile.startProxyMode(target);
                    if("general".equals(target)&&tun==null&&!stopping)openVPN();
                }
            }catch(Exception e){
                if(!stopCommand(action)&&"general".equals(target)){closeVPN();try{Mobile.stopProxyMode("general");}catch(Exception ignored){}}
                startupError=e.getMessage()==null?"Ошибка запуска":e.getMessage();
            }
            finally {ui.post(()->{if(!destroyed&&!stopping){pending=Math.max(0,pending-1);busy=pending>0;transition=busy;pollStatus();refresh();}});}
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
    // Android rejects loopback destinations even in Builder.excludeRoute().
    // Cover IPv4 except 127/8 using aligned positive CIDRs on every API level.
    // IPv6 loopback is routed by the kernel's local table, not by the VPN.
    private static final String[] VPN_ROUTES={
        "128.0.0.0/1","0.0.0.0/2","64.0.0.0/3","96.0.0.0/4",
        "112.0.0.0/5","120.0.0.0/6","124.0.0.0/7","126.0.0.0/8","::/0"
    };
    private Network physicalNetwork(ConnectivityManager cm){
        Network active=cm.getActiveNetwork();
        NetworkCapabilities caps=active==null?null:cm.getNetworkCapabilities(active);
        if(caps!=null&&caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)&&!caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN))return active;
        // Some firmware reports the VPN as active even for the excluded service.
        // Only use a unique validated physical network; never guess between them.
        Network candidate=null;
        for(Network network:cm.getAllNetworks()){
            NetworkCapabilities other=cm.getNetworkCapabilities(network);
            if(other==null||other.hasTransport(NetworkCapabilities.TRANSPORT_VPN)||!other.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)||!other.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED))continue;
            if(candidate!=null)return null;
            candidate=network;
        }
        return candidate;
    }
    // An IPv6 address alone (e.g. link-local) is not an Internet route.
    private static boolean hasIPv6Internet(LinkProperties properties){
        if(properties==null)return false;
        boolean address=false,route=false;
        for(LinkAddress link:properties.getLinkAddresses()){
            InetAddress ip=link.getAddress();
            if(ip instanceof Inet6Address&&!ip.isLinkLocalAddress()&&!ip.isLoopbackAddress()&&!ip.isAnyLocalAddress()&&!ip.isMulticastAddress())address=true;
        }
        for(RouteInfo r:properties.getRoutes()){
            if(r.getDestination().getPrefixLength()==0&&r.getDestination().getAddress() instanceof Inet6Address)route=true;
        }
        return address&&route;
    }
    private void openVPN() throws Exception {
        String stage="настройка адресов TUN";
        try {
        ConnectivityManager cm=getSystemService(ConnectivityManager.class);
        LinkProperties properties=null;
        // Inspect the physical link before configuring address families.
        try{Network active=physicalNetwork(cm);properties=active==null?null:cm.getLinkProperties(active);}catch(SecurityException ignored){}
        boolean ipv6=hasIPv6Internet(properties);
        Builder builder=new Builder().setSession("lanNet · локальный VPN").setMtu(1500)
            .addAddress("10.231.0.2",30)
            .addDisallowedApplication(getPackageName());
        // Without IPv6 egress, do not offer an unreachable IPv6 route or DNS.
        // Do not call allowFamily(): an unsupported family must not escape VPN.
        if(ipv6)builder.addAddress("fd82:7467:7475::2",64);
        for(String block:VPN_ROUTES){
            if(!ipv6&&block.indexOf(':')>=0)continue;
            stage="маршрут "+block;
            String[] part=block.split("/");
            builder.addRoute(part[0],Integer.parseInt(part[1]));
        }
        stage="настройка DNS";
        // Standard TCP/UDP DNS to these endpoints is carried over HTTPS
        // by the TUN. Android may also negotiate Private DNS independently.
        builder.addDnsServer("8.8.8.8");
        builder.addDnsServer("1.1.1.1");
        stage="создание интерфейса TUN";
        tun=builder.establish();
        if(tun==null)throw new IllegalStateException("Android не создал VPN");
        // Bind each new outbound socket to the current underlying network.
        // fromFd duplicates the descriptor; closing the duplicate leaves Go's
        // socket open. Do not claim successful protection on a failed protect().
        Mobile.setSocketProtector(fd->{
            boolean protectedSocket=false;
            try{protectedSocket=protect((int)fd);}catch(RuntimeException e){android.util.Log.w("lanNet","Socket protection failed",e);}
            try{
                Network network=physicalNetwork(cm);
                if(network!=null){
                    try(ParcelFileDescriptor copy=ParcelFileDescriptor.fromFd((int)fd)){
                        network.bindSocket(copy.getFileDescriptor());
                    }
                    return true;
                }
            }catch(Exception e){android.util.Log.w("lanNet","Underlying socket binding failed",e);}
            return protectedSocket;
        });
        stage="запуск Go-ядра";
        Mobile.startVPN(tun.getFd(),(source,sourcePort,destination,destinationPort,protocol)->{
            if(Build.VERSION.SDK_INT<29)return 0;

            SharedPreferences preferences=getSharedPreferences("tunnel",MODE_PRIVATE);
            Set<String> selected=preferences.getStringSet("apps",Collections.emptySet());
            Set<String> excluded=preferences.getStringSet("apps_excluded",Collections.emptySet());
            try{
                int uid=cm.getConnectionOwnerUid((int)protocol,new InetSocketAddress(source,(int)sourcePort),new InetSocketAddress(destination,(int)destinationPort));
                String[] packages=getPackageManager().getPackagesForUid(uid);
                Set<String> vpn=preferences.getStringSet("apps_xray",Collections.emptySet());
                if(packages!=null){
                    for(String pkg:packages)if(vpn.contains(pkg))return 2;
                    for(String pkg:packages)if(selected.contains(pkg))return 1;
                    for(String pkg:packages)if(excluded.contains(pkg))return -1;
                    long route=0;
                    for(String pkg:packages)route=Math.max(route,Mobile.presetAppRoute(pkg));
                    return route;
                }
            }catch(Exception ignored){}
            return 0;
        });vpnReady=true;
        }catch(Exception e){
            android.util.Log.e("lanNet","VPN startup failed: "+stage,e);
            closeVPN();
            throw new IllegalStateException("Локальный VPN — "+stage+": "+(e.getMessage()==null?e.getClass().getSimpleName():e.getMessage()),e);
        }
    }
    private void closeVPN(){
        vpnReady=false;
        if(tun!=null){try{tun.close();}catch(Exception ignored){}tun=null;}
        try{Mobile.stopVPN();}finally{Mobile.setSocketProtector(null);}
    }
    private static boolean stopCommand(String action){
        return STOP.equals(action)||STOP_TG.equals(action)||STOP_VPN.equals(action);
    }
    @Override public void onRevoke(){
        ui.post(()->{
            if(destroyed||stopping||shutdownQueued)return;
            worker.execute(()->{
                if(destroyed||stopping||shutdownQueued)return;
                try{try{closeVPN();}finally{Mobile.stopProxyMode("general");}}
                catch(Exception e){startupError=String.valueOf(e.getMessage());}
                ui.post(this::refresh);
            });
        });
    }
    // A bound VpnService may not receive onDestroy until its TUN is released.
    // Serialize teardown with start/stop, including exits from the notification.
    private volatile boolean shutdownQueued;
    private void shutdown(boolean explicit){
        if(shutdownQueued)return;
        shutdownQueued=true;
        stopping=true;transition=true;busy=true;
        ui.removeCallbacks(tick);
        worker.execute(()->{
            String exitError="";
            try{
                try{closeVPN();}
                finally{
                    if(explicit)Mobile.stopAll(new java.io.File(getFilesDir(),"proxy-modes.json").getAbsolutePath());
                    else Mobile.stop();
                }
            }catch(Exception e){exitError=e.getMessage()==null?"Ошибка остановки":e.getMessage();}
            finally{
                final String error=exitError;
                ui.post(()->{
                    panelURL="";statusJSON="{}";tgReady=false;vpnReady=false;
                    packetCounts="0 / 0";startupError=error;transition=false;
                    if(!destroyed){
                        stopForeground(STOP_FOREGROUND_REMOVE);
                        stopSelf();
                    }
                    stopping=false;
                });
            }
        });
    }
    @Override public void onDestroy(){
        destroyed=true;
        unregisterReceiver(panelReceiver);
        shutdown(false);
        stopForeground(STOP_FOREGROUND_REMOVE);
        super.onDestroy();
    }
}
