package tunnel

import (
	"context"
	"fmt"
	"net/netip"
	"os/exec"

	"lanvia/internal/protocol"

	"golang.zx2c4.com/wireguard/tun"
)

func openAdapter(ctx context.Context, local netip.Addr) (tun.Device, error) {
	adapter, err := tun.CreateTUN("lanvia%d", mtu)
	if err != nil {
		return nil, fmt.Errorf("创建 Lanvia 网卡失败（需要 /dev/net/tun 和 CAP_NET_ADMIN）：%w", err)
	}
	name, err := adapter.Name()
	if err == nil {
		address := netip.PrefixFrom(local, protocol.TunnelNetwork(local).Bits()).String()
		err = ipCommand(ctx, "address", "add", address, "dev", name)
	}
	if err == nil {
		err = ipCommand(ctx, "link", "set", "dev", name, "up")
	}
	if err != nil {
		adapter.Close()
		return nil, err
	}
	return adapter, nil
}

func ipCommand(ctx context.Context, args ...string) error {
	out, err := exec.CommandContext(ctx, "ip", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("配置 Lanvia 网卡：%w %s", err, out)
	}
	return nil
}
