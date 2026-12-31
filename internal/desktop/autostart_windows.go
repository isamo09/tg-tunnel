package desktop
import ("golang.org/x/sys/windows/registry";"os")
const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`
func startupMatches(tray bool)bool{
 exe,e:=startupExecutable();if e!=nil{return false}
 k,e:=registry.OpenKey(registry.CURRENT_USER,runKey,registry.QUERY_VALUE);if e!=nil{return false};defer k.Close()
 v,_,e:=k.GetStringValue("lanNet")
 return e==nil&&v=="\""+exe+"\""+traySuffix(tray)
}
func setStartup(enabled, tray bool)error{
 if !enabled{
  k,e:=registry.OpenKey(registry.CURRENT_USER,runKey,registry.SET_VALUE)
  if os.IsNotExist(e){return nil};if e!=nil{return e};defer k.Close()
  e=k.DeleteValue("lanNet");if os.IsNotExist(e){return nil};return e
 }
 exe,e:=startupExecutable();if e!=nil{return e}
 k,_,e:=registry.CreateKey(registry.CURRENT_USER,runKey,registry.SET_VALUE);if e!=nil{return e};defer k.Close()
 return k.SetStringValue("lanNet","\""+exe+"\""+traySuffix(tray))
}
