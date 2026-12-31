package desktop
import ("bytes";"encoding/xml";"os";"path/filepath";"strings")
func startupEntry(tray bool)(string,[]byte,error){
 home,e:=os.UserHomeDir();if e!=nil{return "",nil,e}
 exe,e:=startupExecutable();if e!=nil{return "",nil,e}
 args:=[]string{exe}
 if i:=strings.LastIndex(exe,".app/Contents/MacOS/");i>=0 {args=[]string{"/usr/bin/open","-a",exe[:i+4]}}
 if tray {
  if len(args)>1 {args=append(args,"--args")}
  args=append(args,trayArg)
 }
 var b bytes.Buffer
 b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd"><plist version="1.0"><dict><key>Label</key><string>org.lannet.login</string><key>ProgramArguments</key><array>`)
 for _,arg:=range args {b.WriteString("<string>");if e=xml.EscapeText(&b,[]byte(arg));e!=nil{return "",nil,e};b.WriteString("</string>")}
 b.WriteString("</array><key>RunAtLoad</key><true/></dict></plist>")
 return filepath.Join(home,"Library","LaunchAgents","org.lannet.login.plist"),b.Bytes(),nil
}
func startupMatches(tray bool)bool{p,b,e:=startupEntry(tray);return e==nil&&fileStartupEnabled(p,b)}
func setStartup(enabled, tray bool)error{p,b,e:=startupEntry(tray);if e!=nil{return e};return writeStartupFile(p,b,enabled)}
