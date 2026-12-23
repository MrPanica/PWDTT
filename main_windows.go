//go:build windows

package main

import (
	"context"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/energye/systray"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"pwdtt/backend"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed assets/icons/icon.png
var appIcon []byte

//go:embed assets/icons/icon.ico
var trayIcon []byte

//go:embed assets/wintun.dll
var wintunDLL []byte

var (
	trayReady    atomic.Bool
	trayStopping atomic.Bool
	trayStop     = make(chan struct{})
	trayExited   = make(chan struct{})
	trayStopOnce sync.Once
	trayExitOnce sync.Once
)

func startTray(ctx context.Context) {
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		systray.Run(func() {
			if trayStopping.Load() {
				systray.Quit()
				return
			}

			restore := func() {
				wailsruntime.WindowUnminimise(ctx)
				wailsruntime.WindowShow(ctx)
			}

			systray.SetIcon(trayIcon)
			systray.SetTooltip("PWDTT")
			systray.SetOnClick(func(systray.IMenu) { restore() })
			systray.SetOnDClick(func(systray.IMenu) { restore() })
			systray.SetOnRClick(func(menu systray.IMenu) {
				if menu != nil {
					_ = menu.ShowMenu()
				}
			})

			show := systray.AddMenuItem("Show PWDTT", "Restore PWDTT")
			show.Click(restore)
			systray.AddSeparator()
			exit := systray.AddMenuItem("Exit", "Exit PWDTT")
			exit.Click(func() { wailsruntime.Quit(ctx) })

			trayReady.Store(true)
			go hideMinimisedWindow(ctx)
		}, func() {
			trayReady.Store(false)
			trayExitOnce.Do(func() { close(trayExited) })
			if !trayStopping.Load() {
				wailsruntime.WindowUnminimise(ctx)
				wailsruntime.WindowShow(ctx)
			}
		})
	}()
}

func hideMinimisedWindow(ctx context.Context) {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	var wasHidden bool
	for {
		select {
		case <-trayStop:
			return
		case <-ticker.C:
			if !trayReady.Load() {
				continue
			}
			isMin := wailsruntime.WindowIsMinimised(ctx)
			if isMin && !wasHidden {
				wailsruntime.WindowHide(ctx)
				wasHidden = true
			} else if !isMin && wasHidden {
				wasHidden = false
			}
		}
	}
}

func stopTray() {
	trayStopping.Store(true)
	trayStopOnce.Do(func() { close(trayStop) })
	if trayReady.Load() {
		systray.Quit()
		select {
		case <-trayExited:
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func prepareWebviewUserDataDir() string {
	base := filepath.Join(os.Getenv("LOCALAPPDATA"), "pwdtt")
	if entries, err := os.ReadDir(base); err == nil {
		for _, entry := range entries {
			if entry.IsDir() && strings.HasPrefix(entry.Name(), "webview2") {
				_ = os.RemoveAll(filepath.Join(base, entry.Name()))
			}
		}
	}
	dir := filepath.Join(base, fmt.Sprintf("webview2_%d", os.Getpid()))
	_ = os.MkdirAll(dir, 0700)
	return dir
}

func main() {
	webviewDir := prepareWebviewUserDataDir()
	defer func() { _ = os.RemoveAll(webviewDir) }()
	backend.InitWintun(wintunDLL)
	app := backend.NewApp()
	secondInstanceLaunch := make(chan struct{}, 1)

	err := wails.Run(&options.App{
		Title:     "PWDTT",
		Width:     900,
		Height:    600,
		MinWidth:  800,
		MinHeight: 550,
		Frameless: false,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 255, G: 255, B: 255, A: 1},
		OnStartup: func(ctx context.Context) {
			app.Startup(ctx)
			startTray(ctx)
			go func() {
				for range secondInstanceLaunch {
					wailsruntime.WindowUnminimise(ctx)
					wailsruntime.WindowShow(ctx)
				}
			}()
		},
		OnShutdown: func(ctx context.Context) {
			stopTray()
			app.Shutdown(ctx)
		},
		Bind: []interface{}{app},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "pwdtt-windows-client",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) {
				select {
				case secondInstanceLaunch <- struct{}{}:
				default:
				}
			},
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			WebviewGpuIsDisabled: true,
			WebviewUserDataPath:  webviewDir,
		},
	})
	if err != nil {
		panic(err)
	}
}
