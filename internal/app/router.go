package app

import (
	"fmt"
	"net"
	"net/netip"
	"strconv"

	"github.com/snmp161/krot/internal/awg"
	"github.com/snmp161/krot/internal/cli"
	"github.com/snmp161/krot/internal/errs"
	"github.com/snmp161/krot/internal/router"
)

type routerOutputs struct {
	openwrt  string
	mikrotik string
	vyos     string
}

// buildRouterOutputs prepares all selected router representations before any server changes (SPEC 6.5, 6.16).
func buildRouterOutputs(cmd *cli.Command, amnezia bool, typ awg.Type, values awg.Params, name, privateKey string, addresses []netip.Prefix,
	mtu int, dns, publicKey, psk, endpoint string) (routerOutputs, error) {
	var out routerOutputs
	if !cmd.OpenWrt && !cmd.MikroTik && !cmd.VyOS {
		return out, nil
	}
	for _, selected := range []struct {
		enabled bool
		flag    string
	}{{cmd.MikroTik, "--mikrotik"}, {cmd.VyOS, "--vyos"}} {
		if selected.enabled && amnezia {
			return out, errs.Invalidf("%s supports only WireGuard; AmneziaWG is not supported", selected.flag)
		}
	}
	host, portText, err := net.SplitHostPort(endpoint)
	if err != nil {
		return out, fmt.Errorf("split client endpoint: %w", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return out, fmt.Errorf("parse client endpoint port: %w", err)
	}
	if mtu == 0 {
		mtu = awg.DefaultMTU(awg.TypeWG)
	}
	params := router.Params{
		Name: name, PrivateKey: privateKey, Addresses: addresses, MTU: mtu,
		PublicKey: publicKey, EndpointHost: host, EndpointPort: port, PSK: psk,
		AllowedIPs: cmd.AllowedIPs, Keepalive: keepalive, DNS: dns,
	}
	if amnezia {
		params.Amnezia = &router.AmneziaParams{Type: typ, Values: values}
	}
	if cmd.OpenWrt {
		out.openwrt, err = router.OpenWrt(params)
		if err != nil {
			return out, errs.Wrap(errs.Invalid, err)
		}
	}
	if cmd.MikroTik {
		out.mikrotik = router.MikroTik(params)
	}
	if cmd.VyOS {
		out.vyos = router.VyOS(params)
	}
	return out, nil
}
