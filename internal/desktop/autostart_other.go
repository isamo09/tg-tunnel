//go:build !windows && !linux && !darwin
package desktop
import "fmt"
func startupEnabled()bool{return false}
func setStartup(bool)error{return fmt.Errorf("autostart unavailable")}
