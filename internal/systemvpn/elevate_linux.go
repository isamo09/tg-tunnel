//go:build linux && !android

package systemvpn

import (
 "bufio"
 "fmt"
 "io"
 "os"
 "os/exec"
 "strings"
 "sync"
 "time"

 "github.com/isamo09/tg-tunnel/internal/tunnel"
 "golang.org/x/sys/unix"
)

// Only the short-lived TUN setup shell is privileged. UI, proxy, updates and
// user configuration remain unprivileged. The helper owns its interface and
// removes it (including its routes) when its control pipe closes.
const tunHelper = `
set -eu
PATH=/usr/sbin:/usr/bin:/sbin:/bin
export PATH
name=$1
uid=$2
case "$name" in tgtun[0-9]*) ;; *) exit 2;; esac
case "$name" in *[!a-z0-9]*) exit 2;; esac
case "$uid" in ''|*[!0-9]*) exit 2;; esac
test "$uid" = "${PKEXEC_UID:-}"
ip tuntap add dev "$name" mode tun user "$uid"
cleanup() { ip tuntap del dev "$name" mode tun >/dev/null 2>&1 || :; }
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
printf 'ready\n'
IFS= read -r mode
case "$mode" in v4|v6) ;; *) exit 2;; esac
for route in 0.0.0.0/1 128.0.0.0/1; do
  test -z "$(ip -4 route show exact "$route")"
done
if [ "$mode" = v6 ]; then
  for route in ::/1 8000::/1; do test -z "$(ip -6 route show exact "$route")"; done
fi
ip addr add 10.231.0.2/30 dev "$name"
ip link set dev "$name" mtu 1500 up
if [ "$mode" = v6 ]; then ip -6 addr add fd82:7467:7475::2/64 dev "$name"; fi
for route in 0.0.0.0/1 128.0.0.0/1; do ip -4 route add "$route" dev "$name"; done
if [ "$mode" = v6 ]; then
  for route in ::/1 8000::/1; do ip -6 route add "$route" dev "$name"; done
fi
printf 'configured\n'
# EOF when the GUI exits, crashes, or stops the tunnel.
IFS= read -r stop || :
`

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
  d.input.Close()
  if d.Device!=nil {e=d.Device.Close()}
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
 child:=exec.Command(path,"/bin/sh","-c",tunHelper,"lanNet-TUN",name,fmt.Sprint(os.Getuid()))
 input,e:=child.StdinPipe();if e!=nil{return nil,"",e}
 output,e:=child.StdoutPipe();if e!=nil{input.Close();return nil,"",e}
 child.Stderr=os.Stderr
 if e=child.Start();e!=nil{input.Close();return nil,"",e}
 d:=&elevatedTUN{input:input,output:bufio.NewReader(output),done:make(chan struct{})}
 go func(){child.Wait();close(d.done)}()
 if e=d.await("ready",90*time.Second);e!=nil{d.Close();return nil,"",e}
 fd,e:=unix.Open("/dev/net/tun",unix.O_RDWR|unix.O_CLOEXEC,0)
 if e!=nil {d.Close();return nil,"",e}
 defer unix.Close(fd)
 req,e:=unix.NewIfreq(name)
 if e==nil {req.SetUint16(unix.IFF_TUN|unix.IFF_NO_PI);e=unix.IoctlIfreq(fd,unix.TUNSETIFF,req)}
 if e!=nil {d.Close();return nil,"",e}
 d.Device,e=tunnel.NewFD(fd)
 if e!=nil{d.Close();return nil,"",e}
 return d,name,nil
}
