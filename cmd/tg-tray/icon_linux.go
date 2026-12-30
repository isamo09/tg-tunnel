//go:build desktop && linux && !android

package main

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>
static void prepare_icon(void) {
 g_set_prgname("lannet");
 g_set_application_name("lanNet");
}
static void apply_icon(void *window, const unsigned char *data, size_t n) {
 GtkWindow *w = GTK_WINDOW(window);
 gtk_window_set_wmclass(w, "lannet", "lanNet");
 GdkPixbufLoader *loader = gdk_pixbuf_loader_new_with_type("svg", NULL);
 if (!loader) return;
 if (gdk_pixbuf_loader_write(loader, data, n, NULL) &&
     gdk_pixbuf_loader_close(loader, NULL)) {
   GdkPixbuf *pixbuf = gdk_pixbuf_loader_get_pixbuf(loader);
   if (pixbuf) gtk_window_set_icon(w, pixbuf);
 }
 g_object_unref(loader);
}
*/
import "C"
import (
 "github.com/isamo09/tg-tunnel/internal/panel"
 "unsafe"
)
func prepareDesktopIcon() { C.prepare_icon() }
func applyDesktopIcon(window unsafe.Pointer) {
 iconSVG:=panel.IconSVG()
 if len(iconSVG)>0 { C.apply_icon(window, (*C.uchar)(unsafe.Pointer(&iconSVG[0])), C.size_t(len(iconSVG))) }
}
