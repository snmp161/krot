package router

import (
	"fmt"
	"strings"
)

// MikroTik renders RouterOS 7 commands for a native WireGuard client (SPEC 6.16).
func MikroTik(p Params) string {
	var b strings.Builder
	writeComment(&b, "Requires: RouterOS 7 with native WireGuard. Rename krot-wg if it already exists.", p.DNS)
	fmt.Fprintf(&b, "/interface wireguard add name=krot-wg private-key=%s mtu=%d comment=%s\n",
		routerOSQuote(p.PrivateKey), p.MTU, routerOSQuote(p.Name))
	for _, address := range p.Addresses {
		family := "ip"
		if address.Addr().Is6() {
			family = "ipv6"
		}
		fmt.Fprintf(&b, "/%s address add address=%s interface=krot-wg\n", family, address)
	}
	fmt.Fprintf(&b, "/interface wireguard peers add interface=krot-wg public-key=%s", routerOSQuote(p.PublicKey))
	if p.PSK != "" {
		b.WriteString(" preshared-key=" + routerOSQuote(p.PSK))
	}
	fmt.Fprintf(&b, " endpoint-address=%s endpoint-port=%d allowed-address=%s persistent-keepalive=%d",
		routerOSQuote(p.EndpointHost), p.EndpointPort,
		routerOSQuote(strings.Join(allowedIPs(p.AllowedIPs), ",")), p.Keepalive)
	return b.String()
}
