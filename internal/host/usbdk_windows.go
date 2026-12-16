//go:build windows

package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// UsbDkStatus reads the UsbDk service through the service manager, which an
// unprivileged process may query.
func UsbDkStatus() UsbDkState {
	hvci, _ := probeDeviceGuard()
	state := UsbDkState{HVCI: hvci}
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return state
	}
	defer windows.CloseServiceHandle(scm)
	name, _ := windows.UTF16PtrFromString("UsbDk")
	svc, err := windows.OpenService(scm, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return state
	}
	defer windows.CloseServiceHandle(svc)
	state.Installed = true
	var status windows.SERVICE_STATUS
	if windows.QueryServiceStatus(svc, &status) == nil {
		state.Running = status.CurrentState == windows.SERVICE_RUNNING
	}
	return state
}

// InstallUsbDk verifies the downloaded MSI's Authenticode signature, then
// runs it silently through one UAC prompt and waits for the driver to load.
func InstallUsbDk(ctx context.Context, msi string) error {
	if err := verifySignedFile(msi); err != nil {
		return err
	}
	if err := runMsiexec(ctx, "/i", msi); err != nil {
		return err
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if s := UsbDkStatus(); s.Running {
			return nil
		} else if time.Now().After(deadline) {
			return ErrUsbDkNotLoaded
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// UninstallUsbDk removes UsbDk with the same MSI it was installed from.
func UninstallUsbDk(ctx context.Context, msi string) error {
	if err := verifySignedFile(msi); err != nil {
		return err
	}
	return runMsiexec(ctx, "/x", msi)
}

// usbDkMu serialises UsbDk installs and uninstalls within this process;
// msiexec itself refuses a concurrent install from elsewhere (1618).
var usbDkMu sync.Mutex

func runMsiexec(ctx context.Context, action, msi string) error {
	usbDkMu.Lock()
	defer usbDkMu.Unlock()
	abs, err := filepath.Abs(msi)
	if err != nil {
		return err
	}
	if _, err := os.Stat(abs); err != nil {
		return err
	}
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "msiexec.exe")
	// msiexec keeps running after the caller gives up: never cancel it midway.
	code, err := runElevatedWait(context.WithoutCancel(ctx), exe, action+` "`+abs+`" /qn /norestart`)
	if err != nil {
		return err
	}
	return usbDkExit(code)
}

func verifySignedFile(path string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	file := windows.WinTrustFileInfo{Size: uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})), FilePath: name}
	data := windows.WinTrustData{Size: uint32(unsafe.Sizeof(windows.WinTrustData{})), UIChoice: windows.WTD_UI_NONE,
		UnionChoice: windows.WTD_CHOICE_FILE, FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&file),
		StateAction: windows.WTD_STATEACTION_VERIFY}
	err = windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &data)
	data.StateAction = windows.WTD_STATEACTION_CLOSE
	_ = windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &data)
	if err != nil {
		return errors.Join(errors.New("UsbDk installer signature check failed"), err)
	}
	return nil
}
