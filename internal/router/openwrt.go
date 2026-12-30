package router

import (
	"fmt"
	"strings"

	"github.com/snmp161/krot/internal/awg"
	"github.com/snmp161/krot/internal/i18n"
)

var openWrtAWGOptions = map[string]string{
	"Jc": "awg_jc", "Jmin": "awg_jmin", "Jmax": "awg_jmax",
	"S1": "awg_s1", "S2": "awg_s2", "S3": "awg_s3", "S4": "awg_s4",
	"H1": "awg_h1", "H2": "awg_h2", "H3": "awg_h3", "H4": "awg_h4",
	"I1": "awg_i1", "I2": "awg_i2", "I3": "awg_i3", "I4": "awg_i4", "I5": "awg_i5",
	"HeaderProtectionKey": "awg_header_protection_key", "ContentPaddingAddition": "awg_content_padding_addition",
	"RekeyAfterTime": "awg_rekey_after_time", "RejectAfterTime": "awg_reject_after_time",
	"RekeyTimeout": "awg_rekey_timeout", "KeepaliveTimeout": "awg_keepalive_timeout",
	"MaxHandshakeAttempts": "awg_max_handshake_attempts",
	"RandomTrailers":       "awg_random_trailers", "DisableCookies": "awg_disable_cookies",
}

// OpenWrt renders UCI commands for a WireGuard or AmneziaWG client (SPEC 6.16).
func OpenWrt(p Params) (string, error) {
	requirement := "Requires: wireguard-tools. Rename krot/krot_server if these sections already exist."
	proto := "wireguard"
	peerType := "wireguard_krot"
	if p.Amnezia != nil {
		requirement = "Requires: amneziawg-tools with kmod-amneziawg or amneziawg-go. Rename krot/krot_server if these sections already exist."
		if p.Amnezia.Type == awg.TypeAWG3 {
			requirement = "Requires: amneziawg-tools with kmod-amneziawg or amneziawg-go with AWG 3.1 support. Rename krot/krot_server if these sections already exist."
		}
		proto = "amneziawg"
		peerType = "amneziawg_krot"
	}

	var b strings.Builder
	writeComment(&b, requirement, p.DNS)
	b.WriteString("uci set network.krot=interface\n")
	b.WriteString("uci set network.krot.proto='" + proto + "'\n")
	b.WriteString("uci set network.krot.private_key=" + shellQuote(p.PrivateKey) + "\n")
	fmt.Fprintf(&b, "uci set network.krot.mtu='%d'\n", p.MTU)
	b.WriteString("uci set network.krot.nohostroute='1'\n")
	if p.Amnezia != nil {
		for _, param := range p.Amnezia.Values {
			option, ok := openWrtAWGOptions[param.Key]
			if !ok {
				return "", i18n.Errorf("--openwrt: OpenWrt netifd does not support AmneziaWG parameter %s", param.Key)
			}
			value := param.Value
			if param.Key == "RandomTrailers" || param.Key == "DisableCookies" {
				switch value {
				case "on":
					value = "1"
				case "off":
					value = "0"
				}
			}
			b.WriteString("uci set network.krot." + option + "=" + shellQuote(value) + "\n")
		}
	}
	for _, address := range p.Addresses {
		b.WriteString("uci add_list network.krot.addresses=" + shellQuote(address.String()) + "\n")
	}
	b.WriteString("uci set network.krot_server=" + peerType + "\n")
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
	return b.String(), nil
}
