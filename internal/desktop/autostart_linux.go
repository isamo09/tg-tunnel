package desktop
import ("fmt";"os";"path/filepath";"strings")

func linuxStartupEntry(exe string)([]byte,error) {
 if strings.ContainsAny(exe,"\r\n\x00"){return nil,fmt.Errorf("unsupported executable path")}
 // Desktop Entry Exec has two levels of escaping. % is a field code.
 value:=strings.NewReplacer("\\","\\\\\\\\","\"","\\\\\"","`","\\\\`","$","\\\\$","%","%%").Replace(exe)
 return []byte("[Desktop Entry]\nType=Application\nName=lanNet\nExec=\""+value+"\"\nIcon=lannet\nTerminal=false\nX-GNOME-Autostart-enabled=true\n"),nil
}
func startupEntry()(string,[]byte,error) {
 d,e:=os.UserConfigDir();if e!=nil{return "",nil,e}
 exe,e:=startupExecutable();if e!=nil{return "",nil,e}
 b,e:=linuxStartupEntry(exe)
 return filepath.Join(d,"autostart","lannet.desktop"),b,e
}
func startupEnabled() bool {p,b,e:=startupEntry();return e==nil&&fileStartupEnabled(p,b)}
func setStartup(enabled bool) error {p,b,e:=startupEntry();if e!=nil{return e};return writeStartupFile(p,b,enabled)}
