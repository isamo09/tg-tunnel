//go:build !windows && !linux && !darwin
package desktop
import "fmt"
func startupMatches(bool)bool{return false}
func setStartup(bool,bool)error{return fmt.Errorf("autostart unavailable")}
