package tunnel

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"lanvia/internal/protocol"

	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/tun"
)

func openAdapter(ctx context.Context, local netip.Addr) (tun.Device, error) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return nil, fmt.Errorf("请以管理员身份运行 Lanvia")
	}
	const name = "Lanvia Private Network"
	tun.WintunTunnelType = "Lanvia"
	adapter, err := tun.CreateTUN(name, mtu)
	if err != nil {
		return nil, fmt.Errorf("创建 Lanvia 网卡失败，请确认 wintun.dll 和 Lanvia 位于同一目录：%w", err)
	}
	if err = netsh(ctx, "interface", "ipv4", "set", "address", "name="+name,
		"source=static", "address="+local.String(), "mask="+net.IP(net.CIDRMask(protocol.TunnelNetwork(local).Bits(), 32)).String(), "gateway=none", "store=active"); err == nil {
		err = netsh(ctx, "interface", "ipv4", "set", "subinterface", "interface="+name, "mtu=1280", "store=active")
	}
	if err != nil {
		adapter.Close()
		return nil, err
	}
	return adapter, nil
}

func netsh(ctx context.Context, args ...string) error {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, filepath.Join(system, "netsh.exe"), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("配置 Lanvia 网卡：%w %s", err, out)
	}
	return nil
}
