//go:build desktop && linux && !android

package main

/*
#cgo pkg-config: gtk+-3.0 webkit2gtk-4.1 gmodule-2.0
#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include <gmodule.h>

static GtkWindow *main_window;
static GtkStatusIcon *legacy_tray;
static GtkWidget *tray_menu;
static gpointer indicator;
static GModule *indicator_lib;
static WebKitWebView *panel_view;
static gint64 last_crash;
static unsigned crash_count;

typedef gpointer (*indicator_new_fn)(const gchar*,const gchar*,int);
typedef void (*indicator_status_fn)(gpointer,int);
typedef void (*indicator_menu_fn)(gpointer,GtkMenu*);

static void prepare_icon(void) {
 g_set_prgname("lannet");
 g_set_application_name("lanNet");
 // The UI is plain HTML/CSS. Avoid NVIDIA EGL/DMABUF rendering crashes.
 g_setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1", TRUE);
}
static WebKitWebView *find_webview(GtkWidget *widget) {
 if (WEBKIT_IS_WEB_VIEW(widget)) return WEBKIT_WEB_VIEW(widget);
 if (!GTK_IS_CONTAINER(widget)) return NULL;
 GList *children = gtk_container_get_children(GTK_CONTAINER(widget));
 WebKitWebView *result = NULL;
 for (GList *p=children;p&&!result;p=p->next) result=find_webview(GTK_WIDGET(p->data));
 g_list_free(children);
 return result;
}
static gboolean reload_panel(gpointer data) {
 WebKitWebView *view=WEBKIT_WEB_VIEW(data);
 webkit_web_view_reload(view);
 return G_SOURCE_REMOVE;
}
static void process_terminated(WebKitWebView *view, WebKitWebProcessTerminationReason reason, gpointer data) {
 (void)reason;(void)data;
 gint64 now=g_get_monotonic_time();
 if (now-last_crash>60*G_USEC_PER_SEC) crash_count=0;
 last_crash=now;
 if (++crash_count<=2) {
  g_timeout_add_full(G_PRIORITY_DEFAULT, 500, reload_panel, g_object_ref(view), g_object_unref);
 }
}
static void open_panel(GtkWidget *item, gpointer data) {
 (void)item;(void)data;
 if (main_window) {
  gtk_widget_show(GTK_WIDGET(main_window));
  gtk_window_deiconify(main_window);
  gtk_window_present(main_window);
 }
}
static void manual_reload(GtkWidget *item, gpointer data) {
 open_panel(item,data);
 crash_count=0;
 if(panel_view) webkit_web_view_reload(panel_view);
}
static void exit_app(GtkWidget *item, gpointer data) {
 (void)item;(void)data;
 if (gtk_main_level()>0) gtk_main_quit();
}
static void tray_activate(GtkStatusIcon *icon,gpointer data) {
 (void)icon;(void)data;open_panel(NULL,NULL);
}
static void tray_popup(GtkStatusIcon *icon,guint button,guint activation_time,gpointer data) {
 (void)data;
 gtk_menu_popup(GTK_MENU(tray_menu),NULL,NULL,gtk_status_icon_position_menu,icon,button,activation_time);
}
static gboolean has_sni_host(void) {
 GDBusConnection *bus=g_bus_get_sync(G_BUS_TYPE_SESSION,NULL,NULL);
 if(!bus) return FALSE;
 GVariant *reply=g_dbus_connection_call_sync(bus,"org.kde.StatusNotifierWatcher","/StatusNotifierWatcher","org.freedesktop.DBus.Properties","Get",g_variant_new("(ss)","org.kde.StatusNotifierWatcher","IsStatusNotifierHostRegistered"),G_VARIANT_TYPE("(v)"),G_DBUS_CALL_FLAGS_NO_AUTO_START,400,NULL,NULL);
 gboolean exists=FALSE;
 if(reply){GVariant *value=NULL;g_variant_get(reply,"(v)",&value);if(value){if(g_variant_is_of_type(value,G_VARIANT_TYPE_BOOLEAN))exists=g_variant_get_boolean(value);g_variant_unref(value);}g_variant_unref(reply);}
 g_object_unref(bus);
 return exists;
}
static void hide_window(void) {
 if (!main_window) return;
 // Without a tray host, minimize rather than hide an unrecoverable window.
 if ((indicator && has_sni_host()) || (legacy_tray && gtk_status_icon_is_embedded(legacy_tray))) gtk_widget_hide(GTK_WIDGET(main_window));
 else gtk_window_iconify(main_window);
}
static gboolean window_delete(GtkWidget *widget,GdkEvent *event,gpointer data) {
 (void)widget;(void)event;(void)data;hide_window();return TRUE;
}
static void make_tray(GdkPixbuf *pixbuf) {
 tray_menu=gtk_menu_new();
 GtkWidget *open=gtk_menu_item_new_with_label("Открыть lanNet");
 GtkWidget *reload=gtk_menu_item_new_with_label("Перезагрузить панель");
 GtkWidget *quit=gtk_menu_item_new_with_label("Выйти");
 gtk_menu_shell_append(GTK_MENU_SHELL(tray_menu),open);
 gtk_menu_shell_append(GTK_MENU_SHELL(tray_menu),reload);
 gtk_menu_shell_append(GTK_MENU_SHELL(tray_menu),gtk_separator_menu_item_new());
 gtk_menu_shell_append(GTK_MENU_SHELL(tray_menu),quit);
 g_signal_connect(open,"activate",G_CALLBACK(open_panel),NULL);
 g_signal_connect(reload,"activate",G_CALLBACK(manual_reload),NULL);
 g_signal_connect(quit,"activate",G_CALLBACK(exit_app),NULL);
 gtk_widget_show_all(tray_menu);
 // Optional StatusNotifier/AppIndicator support for KDE and GNOME extensions.
 // Dynamically load; old systems can still use the XEmbed status icon.
 const char *names[]={"libayatana-appindicator3.so.1","libappindicator3.so.1",NULL};
 for(int i=0;names[i]&&!indicator_lib;i++) indicator_lib=g_module_open(names[i],G_MODULE_BIND_LAZY);
 if(indicator_lib && has_sni_host()) {
  indicator_new_fn make=NULL;
  indicator_status_fn set_status=NULL;
  indicator_menu_fn set_menu=NULL;
  if(g_module_symbol(indicator_lib,"app_indicator_new",(gpointer*)&make)&&
     g_module_symbol(indicator_lib,"app_indicator_set_status",(gpointer*)&set_status)&&
     g_module_symbol(indicator_lib,"app_indicator_set_menu",(gpointer*)&set_menu)){
   const char *name=gtk_icon_theme_has_icon(gtk_icon_theme_get_default(),"lannet")?"lannet":"network-vpn";
   indicator=make("lannet",name,0);
   if(indicator){set_menu(indicator,GTK_MENU(tray_menu));set_status(indicator,1);return;}
  }
 }
 legacy_tray=pixbuf?gtk_status_icon_new_from_pixbuf(pixbuf):gtk_status_icon_new_from_icon_name("network-vpn");
 gtk_status_icon_set_tooltip_text(legacy_tray,"lanNet");
 g_signal_connect(legacy_tray,"activate",G_CALLBACK(tray_activate),NULL);
 g_signal_connect(legacy_tray,"popup-menu",G_CALLBACK(tray_popup),NULL);
 gtk_status_icon_set_visible(legacy_tray,TRUE);
}
static void apply_icon(void *window, const unsigned char *data, size_t n) {
 main_window=GTK_WINDOW(window);
 gtk_window_set_wmclass(main_window,"lannet","lanNet");
 panel_view=find_webview(GTK_WIDGET(main_window));
 if(panel_view){
  WebKitSettings *settings=webkit_web_view_get_settings(panel_view);
  webkit_settings_set_hardware_acceleration_policy(settings,WEBKIT_HARDWARE_ACCELERATION_POLICY_NEVER);
  webkit_settings_set_enable_webgl(settings,FALSE);
  g_signal_connect(panel_view,"web-process-terminated",G_CALLBACK(process_terminated),NULL);
 }
 GdkPixbufLoader *loader=gdk_pixbuf_loader_new_with_type("svg",NULL);
 GdkPixbuf *pixbuf=NULL;
 if(loader && gdk_pixbuf_loader_write(loader,data,n,NULL) && gdk_pixbuf_loader_close(loader,NULL)){
  pixbuf=gdk_pixbuf_loader_get_pixbuf(loader);
  if(pixbuf) gtk_window_set_icon(main_window,pixbuf);
 }
 make_tray(pixbuf);
 if(loader)g_object_unref(loader);
 g_signal_connect(main_window,"delete-event",G_CALLBACK(window_delete),NULL);
}
*/
import "C"
import (
 "github.com/isamo09/tg-tunnel/internal/panel"
 "github.com/webview/webview_go"
 "unsafe"
)
func prepareDesktopIcon() { C.prepare_icon() }
func applyDesktopIcon(window unsafe.Pointer) {
 iconSVG:=panel.IconSVG()
 if len(iconSVG)>0 { C.apply_icon(window, (*C.uchar)(unsafe.Pointer(&iconSVG[0])), C.size_t(len(iconSVG))) }
}
func desktopHide(w webview.WebView) func() {return func(){w.Dispatch(func(){C.hide_window()})}}
