//go:build windows

package desktop

import (
 "errors"
 "fmt"
 "os"
 "syscall"
 "unsafe"
)

func (a *App) requestVPNPrivileges(err error) error {
 // ERROR_ACCESS_DENIED and ERROR_PRIVILEGE_NOT_HELD. Never elevate for
 // DNS, timeout, missing DLL, or other ordinary errors.
 if !errors.Is(err,syscall.Errno(5)) && !errors.Is(err,syscall.Errno(1314)) {return err}
 for _,arg:=range os.Args {if arg=="--start-vpn-elevated" {return err}}
 if a.Panel==nil || a.exit==nil {return err}
 exe,e:=os.Executable();if e!=nil{return err}
 path,_:=syscall.UTF16PtrFromString(exe)
 verb,_:=syscall.UTF16PtrFromString("runas")
 args,_:=syscall.UTF16PtrFromString("--start-vpn-elevated")
 r,_,_:=syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW").Call(0,uintptr(unsafe.Pointer(verb)),uintptr(unsafe.Pointer(path)),uintptr(unsafe.Pointer(args)),0,1)
 if r<=32 {return fmt.Errorf("%w; запрос прав администратора отклонён или не выполнен",err)}
 go a.exit()
 return fmt.Errorf("Перезапуск lanNet с правами администратора")
}
