//go:build desktop

package main

import (
	"context"
	"errors"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const reopenDesktopEvent = `Local\LanviaDesktopShow`

func desktopContext(ctx context.Context) context.Context { return ctx }
func daemonAllowed() bool                                { return windows.GetCurrentProcessToken().IsElevated() }

func desktopPermission(context.Context) (string, string) {
	if !daemonAllowed() {
		return "required", "Windows 需要管理员权限来配置 Lanvia 虚拟网卡。"
	}
	return "", ""
}

func (s *DesktopService) authorize(context.Context) (string, error) {
	if daemonAllowed() {
		return "", nil
	}
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, err := windows.UTF16PtrFromString(executable)
	if err != nil {
		return "", err
	}
	if err := windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return "", errors.New("已取消 Windows 授权，可从权限引导重试")
		}
		return "", err
	}
	return "relaunch", nil
}

func openDesktopNetworkSettings() error {
	return errors.New("请通过 Lanvia 的 Windows 网络权限引导完成授权")
}

func signalOpenDesktopWindow() bool {
	name, _ := windows.UTF16PtrFromString(reopenDesktopEvent)
	event, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(event)
	return windows.SetEvent(event) == nil
}

func watchDesktopWindow(ctx context.Context, show func()) {
	if !daemonAllowed() {
		return
	}
	// Grant the same signed-in Windows user permission to signal the window.
	token := windows.GetCurrentProcessToken()
	user, err := token.GetTokenUser()
	if err != nil {
		return
	}
	descriptor, err := windows.SecurityDescriptorFromString(
		"D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;0x00000002;;;" + user.User.Sid.String() + ")S:(ML;;NW;;;ME)",
	)
	if err != nil {
		return
	}
	attrs := windows.SecurityAttributes{
		Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: descriptor,
	}
	name, _ := windows.UTF16PtrFromString(reopenDesktopEvent)
	event, err := windows.CreateEvent(&attrs, 0, 0, name)
	if err != nil {
		if event != 0 {
			windows.CloseHandle(event)
		}
		return
	}
	go func() {
		defer windows.CloseHandle(event)
		for ctx.Err() == nil {
			result, err := windows.WaitForSingleObject(event, uint32(time.Second/time.Millisecond))
			if err != nil {
				return
			}
			if result == windows.WAIT_OBJECT_0 && ctx.Err() == nil {
				show()
			}
		}
	}()
}
