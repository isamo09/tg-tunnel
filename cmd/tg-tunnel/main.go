package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/isamo09/tg-tunnel/internal/core"
	"github.com/isamo09/tg-tunnel/internal/panel"
	"github.com/isamo09/tg-tunnel/internal/version"
)

func main() {
	port := flag.Int("port", 1443, "preferred local MTProto port; automatic fallback")
	web := flag.Int("web-port", 0, "preferred local web panel port; 0 = automatic")
	secret := flag.String("secret", "", "32 hex characters (or random per process)")
	pins := flag.String("dc-ip", "2:149.154.167.220,4:149.154.167.220", "comma-separated DC:IP WSS overrides; empty = DNS only")
	fallback := flag.Bool("tcp-fallback", false, "allow direct TCP fallback if WSS fails")
	showVersion := flag.Bool("version", false, "show version and exit")
	checkUpdate := flag.Bool("check-update", false, "check GitHub releases and exit")
	openBrowser := flag.Bool("open-browser", false, "open local panel in default browser")
	flag.Parse()
	if *showVersion {
		fmt.Println(version.Current)
		return
	}
	if *checkUpdate {
		result, e := version.Check(context.Background())
		if e != nil {
			log.Fatal(e)
		}
		json.NewEncoder(os.Stdout).Encode(result)
		return
	}
	ips := map[int]string{}
	if *pins != "" {
		for _, part := range strings.Split(*pins, ",") {
			a, b, ok := strings.Cut(part, ":")
			dc, e := strconv.Atoi(a)
			if !ok || e != nil {
				log.Fatal("invalid -dc-ip")
			}
			ips[dc] = b
		}
	}
	p, e := core.New(core.Config{Port: *port, Secret: *secret, DCIPs: ips, TCPFallback: *fallback})
	if e != nil {
		log.Fatal(e)
	}
	if e = p.Start(); e != nil {
		log.Fatal(e)
	}
	defer p.Stop()
	ui, e := panel.New(p, *web)
	if e != nil {
		p.Stop()
		log.Fatal(e)
	}
	defer ui.Close()
	fmt.Println("TG Tunnel", version.Current)
	fmt.Printf("MTProto: 127.0.0.1:%d\n", p.Status().Port)
	if *port != 0 && *port != p.Status().Port {
		fmt.Printf("Preferred MTProto port %d unavailable; using %d.\n", *port, p.Status().Port)
	}
	fmt.Println("Open local panel:", ui.URL)
	if *openBrowser {
		var cmd *exec.Cmd
		switch runtime.GOOS {
		case "windows":
			cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", ui.URL)
		case "darwin":
			cmd = exec.Command("open", ui.URL)
		case "linux":
			cmd = exec.Command("xdg-open", ui.URL)
		}
		if cmd != nil {
			if e := cmd.Start(); e != nil {
				log.Print(e)
			} else {
				go cmd.Wait()
			}
		}
	}
	fmt.Println("Keep this process running. Ctrl+C to quit.")
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
}
