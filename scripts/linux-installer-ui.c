// GTK 3 native frontend for the universal self-extracting installer.
// No privileged operations here; stdout is the explicitly selected action.
#include <gtk/gtk.h>
#include <stdio.h>
#include <string.h>

static GtkWidget *window, *entry, *grant, *shortcut;
static const char *installed;
static void message(GtkMessageType kind, const char *text) {
    GtkWidget *d=gtk_message_dialog_new(GTK_WINDOW(window),GTK_DIALOG_MODAL,kind,GTK_BUTTONS_OK,"%s",text);
    gtk_dialog_run(GTK_DIALOG(d)); gtk_widget_destroy(d);
}
static void browse(GtkButton *b, gpointer data) {
    (void)b;(void)data;
    GtkWidget *d=gtk_file_chooser_dialog_new("Каталог установки",GTK_WINDOW(window),GTK_FILE_CHOOSER_ACTION_SELECT_FOLDER,"Отмена",GTK_RESPONSE_CANCEL,"Выбрать",GTK_RESPONSE_ACCEPT,NULL);
    gtk_file_chooser_set_current_folder(GTK_FILE_CHOOSER(d),gtk_entry_get_text(GTK_ENTRY(entry)));
    if(gtk_dialog_run(GTK_DIALOG(d))==GTK_RESPONSE_ACCEPT) {
        char *name=gtk_file_chooser_get_filename(GTK_FILE_CHOOSER(d));
        gtk_entry_set_text(GTK_ENTRY(entry),name);g_free(name);
    }
    gtk_widget_destroy(d);
}
static void install_click(GtkButton *b,gpointer data) {
    (void)b;(void)data;
    const char *path=gtk_entry_get_text(GTK_ENTRY(entry));
    if(path[0]!='/'||!strcmp(path,"/")||strpbrk(path,"\n\r\t\"\\$`%")) {
        message(GTK_MESSAGE_ERROR,"Укажите допустимый абсолютный путь.");return;
    }
    if(*installed && strcmp(installed,path)) {
        message(GTK_MESSAGE_WARNING,"Для смены каталога сначала удалите установленную версию. Настройки сохранятся.");return;
    }
    printf("install\n%s\n%d\n%d\n",path,
        gtk_toggle_button_get_active(GTK_TOGGLE_BUTTON(grant)),
        gtk_toggle_button_get_active(GTK_TOGGLE_BUTTON(shortcut)));
    gtk_main_quit();
}
static void remove_click(GtkButton *b,gpointer data) {
    (void)b;(void)data;
    GtkWidget *d=gtk_message_dialog_new(GTK_WINDOW(window),GTK_DIALOG_MODAL,GTK_MESSAGE_QUESTION,GTK_BUTTONS_NONE,"Удалить lanNet?");
    gtk_message_dialog_format_secondary_text(GTK_MESSAGE_DIALOG(d),"Пользовательские настройки останутся. Разрешение VPN будет отозвано.");
    gtk_dialog_add_buttons(GTK_DIALOG(d),"Отмена",GTK_RESPONSE_CANCEL,"Удалить",GTK_RESPONSE_ACCEPT,NULL);
    int response=gtk_dialog_run(GTK_DIALOG(d));gtk_widget_destroy(d);
    if(response==GTK_RESPONSE_ACCEPT){puts("remove");gtk_main_quit();}
}
static void cancel_click(GtkWidget *w,gpointer data){(void)w;(void)data;puts("cancel");gtk_main_quit();}
static GtkWidget *label(const char *text,const char *style) {
    GtkWidget *l=gtk_label_new(text);gtk_label_set_xalign(GTK_LABEL(l),0);
    gtk_label_set_line_wrap(GTK_LABEL(l),TRUE);
    if(style)gtk_style_context_add_class(gtk_widget_get_style_context(l),style);
    return l;
}
int main(int argc,char **argv) {
    if(argc!=4 && argc!=3)return 2;
    if(!gtk_init_check(NULL,NULL))return 3;
    if(argc==3 && !strcmp(argv[1],"--message")){window=NULL;message(GTK_MESSAGE_INFO,argv[2]);return 0;}
    if(argc!=4)return 2;
    installed=argv[2];
    GtkCssProvider *css=gtk_css_provider_new();
    gtk_css_provider_load_from_data(css,
       "window,dialog {background:#12161f;color:#edf0fa;} label {color:#edf0fa;} "
       ".heading {font-size:26px;font-weight:bold;} .muted {color:#a5afc0;} "
       "button {background-image:none;background-color:#273341;color:#edf0fa;border:1px solid #3b4658;border-radius:12px;padding:10px 14px;text-shadow:none;} "
       "button:hover {background-color:#354359;} button.primary {background-color:#cdb3fa;color:#211733;font-weight:bold;} "
       "button.destructive {color:#ffb6b6;} entry {background:#171d29;color:#edf0fa;border:1px solid #3b4658;border-radius:8px;padding:7px;} "
       "expander {padding:8px;}",-1,NULL);
    gtk_style_context_add_provider_for_screen(gdk_screen_get_default(),GTK_STYLE_PROVIDER(css),GTK_STYLE_PROVIDER_PRIORITY_APPLICATION);
    g_object_unref(css);
    window=gtk_window_new(GTK_WINDOW_TOPLEVEL);gtk_window_set_title(GTK_WINDOW(window),"lanNet — установка");
    gtk_window_set_default_size(GTK_WINDOW(window),570,420);gtk_window_set_position(GTK_WINDOW(window),GTK_WIN_POS_CENTER);
    g_signal_connect(window,"destroy",G_CALLBACK(cancel_click),NULL);
    GtkWidget *box=gtk_box_new(GTK_ORIENTATION_VERTICAL,14);gtk_container_set_border_width(GTK_CONTAINER(box),25);gtk_container_add(GTK_CONTAINER(window),box);
    GtkWidget *header=gtk_box_new(GTK_ORIENTATION_HORIZONTAL,15);
    GdkPixbuf *pix=gdk_pixbuf_new_from_file_at_scale(argv[3],64,64,TRUE,NULL);
    if(pix){gtk_box_pack_start(GTK_BOX(header),gtk_image_new_from_pixbuf(pix),FALSE,FALSE,0);g_object_unref(pix);}
    GtkWidget *titles=gtk_box_new(GTK_ORIENTATION_VERTICAL,3);
    gtk_box_pack_start(GTK_BOX(titles),label("lanNet","heading"),FALSE,FALSE,0);
    gtk_box_pack_start(GTK_BOX(titles),label(*installed?"Управление установленным приложением":"Установка приложения","muted"),FALSE,FALSE,0);
    gtk_box_pack_start(GTK_BOX(header),titles,TRUE,TRUE,0);gtk_box_pack_start(GTK_BOX(box),header,FALSE,FALSE,0);
    gtk_box_pack_start(GTK_BOX(box),label(*installed?"Приложение уже установлено. Можно обновить или удалить его.":"Будут добавлены приложение и ярлык в меню системы.",NULL),FALSE,FALSE,0);
    GtkWidget *exp=gtk_expander_new("Дополнительные настройки");
    GtkWidget *settings=gtk_box_new(GTK_ORIENTATION_VERTICAL,10);
    gtk_container_set_border_width(GTK_CONTAINER(settings),10);
    gtk_container_add(GTK_CONTAINER(exp),settings);
    gtk_box_pack_start(GTK_BOX(settings),label("Каталог установки","muted"),FALSE,FALSE,0);
    GtkWidget *line=gtk_box_new(GTK_ORIENTATION_HORIZONTAL,8);
    entry=gtk_entry_new();gtk_entry_set_text(GTK_ENTRY(entry),argv[1]);gtk_box_pack_start(GTK_BOX(line),entry,TRUE,TRUE,0);
    GtkWidget *folder=gtk_button_new_with_label("Обзор…");g_signal_connect(folder,"clicked",G_CALLBACK(browse),NULL);
    gtk_box_pack_start(GTK_BOX(line),folder,FALSE,FALSE,0);gtk_box_pack_start(GTK_BOX(settings),line,FALSE,FALSE,0);
    grant=gtk_check_button_new_with_label("Однократно разрешить запуск локального VPN");
    gtk_toggle_button_set_active(GTK_TOGGLE_BUTTON(grant),TRUE);
    gtk_box_pack_start(GTK_BOX(settings),grant,FALSE,FALSE,0);
    shortcut=gtk_check_button_new_with_label("Добавить ярлык на рабочий стол");
    gtk_box_pack_start(GTK_BOX(settings),shortcut,FALSE,FALSE,0);
    gtk_box_pack_start(GTK_BOX(box),exp,FALSE,FALSE,0);
    gtk_box_pack_start(GTK_BOX(box),label("Настройки сохраняются при обновлении и удалении.","muted"),FALSE,FALSE,0);
    GtkWidget *buttons=gtk_box_new(GTK_ORIENTATION_HORIZONTAL,9);
    GtkWidget *cancel=gtk_button_new_with_label("Закрыть");g_signal_connect(cancel,"clicked",G_CALLBACK(cancel_click),NULL);
    gtk_box_pack_start(GTK_BOX(buttons),cancel,FALSE,FALSE,0);
    if(*installed){GtkWidget *remove=gtk_button_new_with_label("Удалить");gtk_style_context_add_class(gtk_widget_get_style_context(remove),"destructive");g_signal_connect(remove,"clicked",G_CALLBACK(remove_click),NULL);gtk_box_pack_start(GTK_BOX(buttons),remove,FALSE,FALSE,0);}
    GtkWidget *install=gtk_button_new_with_label(*installed?"Обновить":"Установить");
    gtk_style_context_add_class(gtk_widget_get_style_context(install),"primary");g_signal_connect(install,"clicked",G_CALLBACK(install_click),NULL);
    gtk_box_pack_end(GTK_BOX(buttons),install,FALSE,FALSE,0);gtk_box_pack_end(GTK_BOX(box),buttons,FALSE,FALSE,0);
    gtk_widget_show_all(window);gtk_main();return 0;
}
