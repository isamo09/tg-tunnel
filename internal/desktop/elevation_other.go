//go:build !windows

package desktop

func (a *App) requestVPNPrivileges(err error) error {return err}
