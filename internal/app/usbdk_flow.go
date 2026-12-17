package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/Nwflower/reims-go/internal/fetch"
	"github.com/Nwflower/reims-go/internal/host"
	"github.com/Nwflower/reims-go/internal/i18n"
	"github.com/Nwflower/reims-go/internal/netproxy"
)

// InstallUsbDk downloads UsbDk's official MSI on demand (pinned URL and
// SHA-256), checks its signature and installs it through one UAC prompt.
// Only the USB panel calls it, on the user's click: UsbDk filters every USB
// device on the host, so it is never installed by default.
func (a *App) InstallUsbDk() error {
	return a.usbDk(host.InstallUsbDk)
}

// UninstallUsbDk removes UsbDk with the same MSI, the way back when the
// driver misbehaves.
func (a *App) UninstallUsbDk() error {
	return a.usbDk(host.UninstallUsbDk)
}

func (a *App) usbDk(run func(context.Context, string) error) error {
	if err := a.requireWritableDataRoot(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(a.baseCtx(), 10*time.Minute)
	defer cancel()
	a.mu.Lock()
	dir := filepath.Join(a.cfg.DataRoot, "cache", "usbdk")
	a.mu.Unlock()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	msi, err := fetch.Resume(ctx, netproxy.NewClient(), host.UsbDkInstallerURL,
		filepath.Join(dir, host.UsbDkInstallerFile), 0, host.UsbDkInstallerSHA256, func(done, total int64) {
			a.emit("reims:usbdk-progress", map[string]int64{"done": done, "total": total})
		})
	if err != nil {
		return errors.New(i18n.T(a.locale(), "usbdk.err.download") + ": " + err.Error())
	}
	a.emit("reims:usbdk-progress", map[string]bool{"applying": true})
	return a.usbDkError(run(ctx, msi))
}

// usbDkError turns the installer's outcomes into what the user can act on.
// A driver that installs but does not load under Memory Integrity is named
// as such rather than retried.
func (a *App) usbDkError(err error) error {
	key := ""
	switch {
	case err == nil:
		return nil
	case errors.Is(err, host.ErrElevationDeclined):
		key = "usbdk.err.declined"
	case errors.Is(err, host.ErrUsbDkBusy):
		key = "usbdk.err.busy"
	case errors.Is(err, host.ErrUsbDkRebootRequired):
		key = "usbdk.err.reboot"
	case errors.Is(err, host.ErrUsbDkNotLoaded) && host.UsbDkStatus().HVCI:
		key = "usbdk.err.hvci"
	case errors.Is(err, host.ErrUsbDkNotLoaded):
		key = "usbdk.err.not_loaded"
	default:
		return err
	}
	return errors.New(i18n.T(a.locale(), key))
}
