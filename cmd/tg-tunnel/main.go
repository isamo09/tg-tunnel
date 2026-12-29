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
	"time"

	"github.com/isamo09/tg-tunnel/internal/core"
	"github.com/isamo09/tg-tunnel/internal/modes"
	"github.com/isamo09/tg-tunnel/internal/panel"
	"github.com/isamo09/tg-tunnel/internal/selfupdate"
	"github.com/isamo09/tg-tunnel/internal/settings"
	"github.com/isamo09/tg-tunnel/internal/version"
)

func main() {
	if selfupdate.HandleHelper() {
		return
	}
	mode := flag.String("mode", "telegram", "telegram or general; explicit choice for CLI/server")
	port := flag.Int("port", 1443, "preferred local MTProto port; automatic fallback")
	web := flag.Int("web-port", 0, "preferred local web panel port; 0 = automatic")
	secret := flag.String("secret", "", "32 hex characters (or random per process)")
	pins := flag.String("dc-ip", "2:149.154.167.220,4:149.154.167.220", "comma-separated DC:IP WSS overrides; empty = DNS only")
	fallback := flag.Bool("tcp-fallback", false, "allow direct TCP fallback if WSS fails")
	showVersion := flag.Bool("version", false, "show version and exit")
	checkUpdate := flag.Bool("check-update", false, "check GitHub releases and exit")
	openBrowser := flag.Bool("open-browser", false, "open local panel in default browser")
	channel := flag.String("update-channel", version.DefaultChannel(), "stable only; prerelease includes stable and preview releases")
	update := flag.Bool("update", false, "download and install a verified newer binary, then exit")
	auto := flag.Bool("auto-update", false, "automatically install newer versions and restart (opt-in)")
	noPanel := flag.Bool("no-panel", false, "headless server; do not start HTTP panel")
	statsEvery := flag.Duration("stats-interval", time.Minute, "periodic JSON server metrics; 0 disables")
	flag.Parse()
	if _, e := version.NormalizeChannel(*channel); e != nil {
		log.Fatal(e)
	}
	if *statsEvery < 0 {
		log.Fatal("invalid stats interval")
	}
	if *showVersion {
		fmt.Println(version.Current)
		return
	}
	if *checkUpdate || *update {
		result, e := version.CheckChannel(context.Background(), *channel)
		if e != nil {
			log.Fatal(e)
		}
		json.NewEncoder(os.Stdout).Encode(result)
		if *update && result.Available {
			if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
				log.Fatal("self-update supported on Linux and Windows only")
			}
			staged, e := selfupdate.Prepare(context.Background(), result)
			if e != nil {
				log.Fatal(e)
			}
			if e = selfupdate.Apply(staged, false); e != nil {
				os.Remove(staged)
				log.Fatal(e)
			}
			fmt.Println("Update staged/installed; start the program again.")
		}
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
	if *secret == "" {
		if cfg, e := settings.Load("server", version.DefaultChannel()); e == nil {
			*secret = cfg.Secret
		} else {
			log.Printf("Cannot persist proxy secret: %v", e)
		}
	}
	p, e := core.New(core.Config{Port: *port, Secret: *secret, DCIPs: ips, TCPFallback: *fallback})
	if e != nil {
		log.Fatal(e)
	}
	m, e := modes.New(p, modes.Profile("server"), *mode)
	if e != nil {
		log.Fatal(e)
	}
	if e = m.Start(); e != nil {
		log.Fatal(e)
	}
	defer m.Stop()
	var ui *panel.Panel
	if !*noPanel {
		ui, e = panel.NewModes(m, *web, nil)
		if e != nil {
			m.Stop()
			log.Fatal(e)
		}
		defer ui.Close()
	}
	fmt.Println("TG Tunnel", version.Current)
	fmt.Printf("%s: 127.0.0.1:%d\n", m.Status().Mode, m.Status().Port)
	if m.Status().Mode == "general" {
		fmt.Printf("Per-app HTTP proxy: 127.0.0.1:%d\n", m.Status().General.AppPort)
	}
	if m.Status().Mode == "telegram" && *port != 0 && *port != p.Status().Port {
		fmt.Printf("Preferred MTProto port %d unavailable; using %d.\n", *port, p.Status().Port)
	}
	if ui != nil {
		fmt.Println("Open local panel:", ui.URL)
	} else {
		if m.Status().Mode == "telegram" {
			fmt.Println("HTTP panel disabled; local MTProto link:", p.Status().Link)
		} else {
			fmt.Println("HTTP panel disabled; configure your HTTP/HTTPS proxy explicitly.")
		}
	}
	if ui != nil && *openBrowser {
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
	var stats <-chan time.Time
	if *statsEvery > 0 {
		t := time.NewTicker(*statsEvery)
		defer t.Stop()
		stats = t.C
	}
	var updates <-chan string
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if *auto && (runtime.GOOS == "linux" || runtime.GOOS == "windows") {
		ch := make(chan string)
		updates = ch
		go func() {
			timer := time.NewTicker(30 * time.Minute)
			defer timer.Stop()
			for {
				r, e := version.CheckChannel(ctx, *channel)
				if e == nil && r.Available {
					var path string
					path, e = selfupdate.Prepare(ctx, r)
					if e == nil {
						select {
						case ch <- path:
							return
						case <-ctx.Done():
							os.Remove(path)
							return
						}
					}
				}
				if e != nil {
					log.Printf("Update: %v", e)
				}
				select {
				case <-timer.C:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	for {
		select {
		case <-sig:
			return
		case <-stats:
			s := m.Status()
			s.Link = ""
			json.NewEncoder(os.Stdout).Encode(s)
		case staged := <-updates:
			log.Println("Applying verified update; restarting")
			if e = selfupdate.Apply(staged, true); e != nil {
				os.Remove(staged)
				log.Printf("Update failed: %v", e)
				updates = nil
				continue
			}
			return
		}
	}
}
