// Package router renders native WireGuard client commands for routers (SPEC 6.16).
package router

import (
	"net/netip"
	"strconv"
	"strings"

	"github.com/snmp161/krot/internal/awg"
)

// AmneziaParams contains the effective AmneziaWG client parameters.
type AmneziaParams struct {
	Type   awg.Type
	Values awg.Params
}

// Params contains the client configuration shared by all router representations.
type Params struct {
	Name         string
	PrivateKey   string
	Addresses    []netip.Prefix
	MTU          int
	PublicKey    string
	EndpointHost string
	EndpointPort int
	PSK          string
	AllowedIPs   []netip.Prefix
	Keepalive    int
	DNS          string
	Amnezia      *AmneziaParams
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

func routerOSQuote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `"` + r.Replace(s) + `"`
}

func writeComment(b *strings.Builder, requirement, dns string) {
	b.WriteString("# " + requirement + "\n")
	b.WriteString("# Routes, NAT, firewall and DNS are not configured; configure routing for AllowedIPs separately.\n")
	if dns != "" {
		b.WriteString("# DNS (not applied): " + dns + "\n")
	}
}

func allowedIPs(prefixes []netip.Prefix) []string {
	out := make([]string, len(prefixes))
	for i, prefix := range prefixes {
		out[i] = prefix.String()
	}
	return out
}

func portString(port int) string {
	return strconv.Itoa(port)
}
