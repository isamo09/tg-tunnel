package desktop

import (
 "fmt"
 "os"
 "path/filepath"
)

// Per-user registration; never install a system-wide or elevated task.
func startupExecutable() (string,error) {
 p,e:=os.Executable()
 if e!=nil{return "",e}
 if !filepath.IsAbs(p){return "",fmt.Errorf("invalid executable path")}
 return p,nil
}
func writeStartupFile(path string, content []byte, enabled bool) error {
 if !enabled {
  if e:=os.Remove(path);e!=nil&&!os.IsNotExist(e){return e}
  return nil
 }
 if e:=os.MkdirAll(filepath.Dir(path),0700);e!=nil{return e}
 f,e:=os.CreateTemp(filepath.Dir(path),".lannet-startup-*")
 if e!=nil{return e}
 defer os.Remove(f.Name())
 if _,e=f.Write(content);e!=nil{f.Close();return e}
 if e=f.Close();e!=nil{return e}
 return os.Rename(f.Name(),path)
}
func fileStartupEnabled(path string, content []byte) bool {
 b,e:=os.ReadFile(path)
 return e==nil&&string(b)==string(content)
}

const trayArg = "--start-minimized"

func StartMinimized() bool {
 for _,arg:=range os.Args[1:] {
  if arg==trayArg {return true}
 }
 return false
}
func traySuffix(tray bool) string {
 if tray {return " "+trayArg}
 return ""
}
