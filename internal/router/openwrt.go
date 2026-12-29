package router

import (
	"fmt"
	"strings"
)

// OpenWrt renders UCI commands for a native WireGuard client (SPEC 6.16).
func OpenWrt(p Params) string {
	var b strings.Builder
	writeComment(&b, "Requires: wireguard-tools. Rename krot/krot_server if these sections already exist.", p.DNS)
	b.WriteString("uci set network.krot=interface\n")
	b.WriteString("uci set network.krot.proto='wireguard'\n")
	b.WriteString("uci set network.krot.private_key=" + shellQuote(p.PrivateKey) + "\n")
	fmt.Fprintf(&b, "uci set network.krot.mtu='%d'\n", p.MTU)
	b.WriteString("uci set network.krot.nohostroute='1'\n")
	for _, address := range p.Addresses {
		b.WriteString("uci add_list network.krot.addresses=" + shellQuote(address.String()) + "\n")
	}
	b.WriteString("uci set network.krot_server=wireguard_krot\n")
	b.WriteString("uci set network.krot_server.description=" + shellQuote(p.Name) + "\n")
	b.WriteString("uci set network.krot_server.public_key=" + shellQuote(p.PublicKey) + "\n")
	if p.PSK != "" {
		b.WriteString("uci set network.krot_server.preshared_key=" + shellQuote(p.PSK) + "\n")
	}
	for _, allowed := range p.AllowedIPs {
		b.WriteString("uci add_list network.krot_server.allowed_ips=" + shellQuote(allowed.String()) + "\n")
	}
	b.WriteString("uci set network.krot_server.endpoint_host=" + shellQuote(p.EndpointHost) + "\n")
	b.WriteString("uci set network.krot_server.endpoint_port=" + shellQuote(portString(p.EndpointPort)) + "\n")
	fmt.Fprintf(&b, "uci set network.krot_server.persistent_keepalive='%d'\n", p.Keepalive)
	b.WriteString("uci set network.krot_server.route_allowed_ips='0'\n")
	b.WriteString("uci commit network\n")
	b.WriteString("ifup krot")
	return b.String()
}
