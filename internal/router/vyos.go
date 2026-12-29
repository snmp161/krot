package router

import (
	"fmt"
	"strings"
)

// VyOS renders configuration-mode commands for a native WireGuard client (SPEC 6.16).
func VyOS(p Params) string {
	var b strings.Builder
	writeComment(&b, "Requires: VyOS with native WireGuard. Rename wg0/krot-server if they already exist.", p.DNS)
	b.WriteString("configure\n")
	b.WriteString("set interfaces wireguard wg0 private-key " + shellQuote(p.PrivateKey) + "\n")
	fmt.Fprintf(&b, "set interfaces wireguard wg0 mtu '%d'\n", p.MTU)
	b.WriteString("set interfaces wireguard wg0 description " + shellQuote(p.Name) + "\n")
	for _, address := range p.Addresses {
		b.WriteString("set interfaces wireguard wg0 address " + shellQuote(address.String()) + "\n")
	}
	b.WriteString("set interfaces wireguard wg0 peer krot-server public-key " + shellQuote(p.PublicKey) + "\n")
	if p.PSK != "" {
		b.WriteString("set interfaces wireguard wg0 peer krot-server preshared-key " + shellQuote(p.PSK) + "\n")
	}
	b.WriteString("set interfaces wireguard wg0 peer krot-server address " + shellQuote(p.EndpointHost) + "\n")
	b.WriteString("set interfaces wireguard wg0 peer krot-server port " + shellQuote(portString(p.EndpointPort)) + "\n")
	for _, allowed := range p.AllowedIPs {
		b.WriteString("set interfaces wireguard wg0 peer krot-server allowed-ips " + shellQuote(allowed.String()) + "\n")
	}
	fmt.Fprintf(&b, "set interfaces wireguard wg0 peer krot-server persistent-keepalive '%d'\n", p.Keepalive)
	b.WriteString("commit\nsave\nexit")
	return b.String()
}
