//go:build windows && !dev && hardwarepreview

package cli

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/Nwflower/reims-go/internal/config"
	"github.com/Nwflower/reims-go/internal/filelock"
	rt "github.com/Nwflower/reims-go/internal/runtime"
	"golang.org/x/sys/windows"
)

const InstanceID = "reims-go-hardware-preview-9d3f6c1e"

// Set by the local preview builder. The ZIP is appended after linking.
var previewSize, previewSHA, previewCommit string

func init() {
	if err := setupPreview(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if len(os.Args) == 1 {
			msg, _ := windows.UTF16PtrFromString(err.Error())
			title, _ := windows.UTF16PtrFromString("Reims Hardware Preview")
			windows.MessageBox(0, msg, title, windows.MB_ICONERROR)
		}
		os.Exit(1)
	}
}

func setupPreview() error {
	home, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	root := filepath.Join(home, "Reims-Hardware-Preview", "profile")
	if err = os.Setenv("REIMS_GO_DATA_ROOT", root); err != nil {
		return err
	}
	if err = os.Setenv("REIMS_GO_LOCATION_FILE", filepath.Join(root, "location.json")); err != nil {
		return err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	unlock, err := filelock.Acquire(ctx, filepath.Join(root, ".preview.lock"), 0)
	if err != nil {
		return err
	}
	defer func() {
		if unlock != nil {
			unlock()
		}
	}()
	_, err = os.Stat(config.DefaultConfigPath())
	upgrade := err == nil
	if !upgrade && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if upgrade && (len(os.Args) != 1 || DesktopWindowPID() != 0 || previewCommit == "") {
		return nil
	}
	cfg := config.Default()
	existing, err := rt.List(cfg)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if upgrade {
		for _, inst := range existing {
			if inst.Commit == previewCommit {
				return nil
			}
		}
		msg, _ := windows.UTF16PtrFromString("安装并切换到随附的预览运行时 " + previewCommit + "（含 ReimsTrackpad 0.1.2）？请先完全关闭虚拟机。旧运行时会保留。选择“否”将继续使用原运行时。")
		title, _ := windows.UTF16PtrFromString("Reims Hardware Preview")
		answer, e := windows.MessageBox(0, msg, title, windows.MB_YESNO|windows.MB_DEFBUTTON2|windows.MB_ICONQUESTION)
		const idYes = 6 // Win32 IDYES
		if e != nil || answer != idYes {
			return e
		}
	} else if len(existing) > 0 {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	f, err := os.Open(exe)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	n, err := strconv.ParseInt(previewSize, 10, 64)
	if err != nil || n <= 0 || n >= info.Size() {
		return errors.New("invalid preview bundle length")
	}
	tmp, err := os.CreateTemp(root, "preview-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	_, err = io.CopyN(io.MultiWriter(tmp, h), io.NewSectionReader(f, info.Size()-n, n), n)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != previewSHA {
		return errors.New("preview runtime SHA256 mismatch")
	}
	if upgrade {
		// Use the normal data-root lock, runtime validation and selection policy.
		unlock()
		unlock = nil
		_, err = run([]string{"runtime", "install", tmp.Name()})
		return err
	}
	inst, err := rt.InstallFromArchive(cfg, tmp.Name())
	if err != nil {
		return err
	}
	cfg.ActiveRuntime = inst.Commit
	return config.Save("", cfg)
}
