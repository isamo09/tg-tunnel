//go:build linux && !android

package systemvpn

import (
 "bufio"
 _ "embed"
 "fmt"
 "io"
 "os"
 "os/exec"
 "strings"
 "sync"
 "syscall"
 "time"

 "github.com/isamo09/tg-tunnel/internal/tunnel"
 "golang.org/x/sys/unix"
)

// Only the short-lived TUN setup shell is privileged. UI, proxy, updates and
// user configuration remain unprivileged. The helper owns its interface and
// removes it (including its routes) when its control pipe closes.
//go:embed lannet-tun-helper.sh
var tunHelper string

type elevatedTUN struct {
 tunnel.Device
 input io.WriteCloser
 output *bufio.Reader
 done chan struct{}
 once sync.Once
}
func (d *elevatedTUN) await(want string, timeout time.Duration) error {
 result:=make(chan error,1)
 go func(){
  line,e:=d.output.ReadString('\n')
  if e==nil && strings.TrimSpace(line)!=want {e=fmt.Errorf("unexpected TUN helper response")}
  result<-e
 }()
 select {
 case e:=<-result: if e!=nil{return fmt.Errorf("TUN authorization/setup failed: %w",e)};return nil
 case <-time.After(timeout): return fmt.Errorf("TUN authorization/setup timed out")
 }
}
func (d *elevatedTUN) configure(v6 bool) error {
 mode:="v4"
 if v6 {mode="v6"}
 if _,e:=fmt.Fprintln(d.input,mode);e!=nil{return e}
 return d.await("configured",15*time.Second)
}
func (d *elevatedTUN) Close() error {
 var e error
 d.once.Do(func(){
  // ip tuntap del must be able to attach to the single-queue device.
  if d.Device!=nil {e=d.Device.Close()}
  d.input.Close()
  select{case <-d.done:case <-time.After(2*time.Second):}
 })
 return e
}
func elevatedDevice(name string)(tunnel.Device,string,error) {
 // Don't unexpectedly prompt on a headless server.
 if os.Getenv("DISPLAY")=="" && os.Getenv("WAYLAND_DISPLAY")=="" {
  return nil,"",fmt.Errorf("TUN requires CAP_NET_ADMIN; run the server with administrator privileges")
 }
 path,e:=exec.LookPath("pkexec")
 if e!=nil {return nil,"",fmt.Errorf("TUN requires administrator rights; install polkit/pkexec and its authentication agent")}
 const installed="/usr/libexec/lannet/tun-helper"
 // Only the installed, root-owned helper is eligible for persistent authorization.
 var child *exec.Cmd
 if info,err:=os.Lstat(installed);err==nil && info.Mode().IsRegular() && info.Mode().Perm()&0022==0 {
  if st,ok:=info.Sys().(*syscall.Stat_t);ok && st.Uid==0 {
   child=exec.Command(path,installed,name,fmt.Sprint(os.Getuid()))
  }
 }
 if child==nil {child=exec.Command(path,"/bin/sh","-c",tunHelper,"lanNet-TUN",name,fmt.Sprint(os.Getuid()))}
 input,e:=child.StdinPipe();if e!=nil{return nil,"",e}
 output,e:=child.StdoutPipe();if e!=nil{input.Close();return nil,"",e}
 child.Stderr=os.Stderr
 if e=child.Start();e!=nil{input.Close();return nil,"",e}
 d:=&elevatedTUN{input:input,output:bufio.NewReader(output),done:make(chan struct{})}
 go func(){child.Wait();close(d.done)}()
 if e=d.await("ready",90*time.Second);e!=nil{d.Close();return nil,"",e}
 fd,e:=unix.Open("/dev/net/tun",unix.O_RDWR|unix.O_CLOEXEC,0)
 if e!=nil {d.Close();return nil,"",e}

 req,e:=unix.NewIfreq(name)
 if e==nil {req.SetUint16(unix.IFF_TUN|unix.IFF_NO_PI);e=unix.IoctlIfreq(fd,unix.TUNSETIFF,req)}
 if e!=nil {unix.Close(fd);d.Close();return nil,"",e}
 d.Device,e=tunnel.NewFD(fd)
 unix.Close(fd)
 if e!=nil{d.Close();return nil,"",e}
 return d,name,nil
}
