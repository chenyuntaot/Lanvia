//go:build desktop

package main

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"net/http"
	"runtime"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"lanvia/internal/topology"
)

const desktopBuild = true

//go:embed ui
var desktopAssets embed.FS

type desktopView struct {
	desktopSnapshot
	Platform string `json:"platform"`
	Version  string `json:"version"`
}

type DesktopService struct {
	core    app
	life    context.Context
	native  *application.App
	changes sync.Mutex
	auth    sync.Mutex
}

func (s *DesktopService) Snapshot(ctx context.Context) desktopView {
	snapshot := s.snapshot(ctx)
	snapshot.Autostart = autostartEnabled()
	return desktopView{snapshot, runtime.GOOS, clientVersion}
}

func (s *DesktopService) Apply(ctx context.Context, request desktopRequest) error {
	s.changes.Lock()
	defer s.changes.Unlock()
	if request.Action == "autostart" {
		return setAutostart(request.Enabled)
	}
	return s.apply(ctx, request)
}

func (s *DesktopService) Authorize(ctx context.Context) (string, error) {
	if !s.auth.TryLock() {
		return "", errors.New("正在等待系统授权")
	}
	defer s.auth.Unlock()
	return s.authorize(ctx)
}

func (s *DesktopService) OpenNetworkSettings() error {
	return openDesktopNetworkSettings()
}

func (s *DesktopService) ReadClipboard() (string, error) {
	value, ok := application.InvokeSyncWithResultAndOther(s.native.Clipboard.Text)
	if !ok {
		return "", errors.New("无法从剪贴板读取文字")
	}
	return value, nil
}

func (s *DesktopService) CopyText(value string) error {
	if !application.InvokeSyncWithResult(func() bool { return s.native.Clipboard.SetText(value) }) {
		return errors.New("无法复制到剪贴板")
	}
	return nil
}

func (s *DesktopService) Quit() {
	s.native.Quit()
}

func (a app) desktop(parent context.Context) error {
	if signalOpenDesktopWindow() {
		return nil
	}
	life, cancel := context.WithCancel(parent)
	defer cancel()
	service := &DesktopService{core: a, life: desktopContext(life)}
	assets, err := fs.Sub(desktopAssets, "ui")
	if err != nil {
		return err
	}
	icon, err := fs.ReadFile(assets, "lanvia-icon.png")
	if err != nil {
		return err
	}

	var showMu sync.Mutex
	var window *application.WebviewWindow
	show := func() {
		showMu.Lock()
		w := window
		showMu.Unlock()
		if w != nil {
			w.Show()
			if w.IsMinimised() {
				w.UnMinimise()
			}
			w.Focus()
		}
	}
	singleID := "app.abilo.desktop"
	if runtime.GOOS == "windows" && !daemonAllowed() {
		singleID += ".authorize"
	}
	var stopAgent func()
	native := application.New(application.Options{
		Name: "Lanvia", Description: "Lanvia 私有网络", Icon: icon,
		Assets: application.AssetOptions{
			Handler: application.BundledAssetFileServer(assets),
			Middleware: func(next http.Handler) http.Handler {
				mux := http.NewServeMux()
				mux.Handle("GET "+topology.Prefix, topology.Assets())
				mux.Handle("/", next)
				return mux
			},
		},
		Services: []application.Service{application.NewService(service)},
		Mac: application.MacOptions{
			ActivationPolicy: application.ActivationPolicyAccessory,
		},
		Windows: application.WindowsOptions{
			WndClass: "LanviaDesktop", DisableQuitOnLastWindowClosed: true,
		},
		Linux: application.LinuxOptions{DisableQuitOnLastWindowClosed: true},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: singleID,
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				show()
			},
		},
		DisableDefaultSignalHandler: true,
		OnShutdown: func() {
			cancel()
			if stopAgent != nil {
				stopAgent()
			}
		},
	})
	service.native = native

	showMu.Lock()
	window = native.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "Lanvia", Width: 1120, Height: 750, MinWidth: 720, MinHeight: 520,
		URL: "/", BackgroundColour: application.NewRGB(25, 23, 36),
		Mac: application.MacWindow{
			TitleBar:                application.MacTitleBarHidden,
			InvisibleTitleBarHeight: 32,
		},
	})
	showMu.Unlock()
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		event.Cancel()
		window.Hide()
	})
	if runtime.GOOS == "darwin" {
		edit := native.NewMenu()
		edit.AddRole(application.AppMenu)
		edit.AddRole(application.EditMenu)
		native.Menu.Set(edit)
		native.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
			show()
		})
	}

	tray := native.SystemTray.New()
	tray.SetTooltip("Lanvia")
	if runtime.GOOS == "darwin" {
		template, err := fs.ReadFile(assets, "tray-template.png")
		if err != nil {
			return err
		}
		tray.SetTemplateIcon(template)
	} else {
		tray.SetIcon(icon)
	}
	menu := native.NewMenu()
	menu.Add("打开 Lanvia").OnClick(func(*application.Context) { show() })
	menu.AddSeparator()
	menu.Add("退出 Lanvia").OnClick(func(*application.Context) { native.Quit() })
	tray.SetMenu(menu)
	if runtime.GOOS != "darwin" {
		tray.OnClick(show)
	}
	watchDesktopWindow(life, show)
	stopAgent = service.startAgent()
	stopSignal := context.AfterFunc(parent, native.Quit)
	defer stopSignal()
	defer stopAgent()
	return native.Run()
}
