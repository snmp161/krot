package router

import (
	"strings"
	"testing"

	"github.com/snmp161/krot/internal/awg"
)

func openWrtAmneziaParams(typ awg.Type, values ...awg.Param) Params {
	p := testParams()
	p.Amnezia = &AmneziaParams{Type: typ, Values: values}
	return p
}

// SPEC 6.16 T82: OpenWrt UCI принимает все поколения AmneziaWG и compat.
func TestOpenWrtAmneziaGolden(t *testing.T) {
	cases := []struct {
		name   string
		params Params
	}{
		{name: "openwrt_awg_compat", params: openWrtAmneziaParams(awg.TypeAWG)},
		{name: "openwrt_awg", params: openWrtAmneziaParams(awg.TypeAWG,
			awg.Param{Key: "Jc", Value: "5"}, awg.Param{Key: "Jmin", Value: "40"},
			awg.Param{Key: "Jmax", Value: "100"}, awg.Param{Key: "S1", Value: "20"},
			awg.Param{Key: "S2", Value: "30"}, awg.Param{Key: "H1", Value: "1001"},
			awg.Param{Key: "H2", Value: "1002"}, awg.Param{Key: "H3", Value: "1003"},
			awg.Param{Key: "H4", Value: "1004"}, awg.Param{Key: "I1", Value: "<b 0xf6ab><r 16>"})},
		{name: "openwrt_awg2", params: openWrtAmneziaParams(awg.TypeAWG2,
			awg.Param{Key: "Jc", Value: "6"}, awg.Param{Key: "Jmin", Value: "50"},
			awg.Param{Key: "Jmax", Value: "120"}, awg.Param{Key: "S1", Value: "21"},
			awg.Param{Key: "S2", Value: "31"}, awg.Param{Key: "S3", Value: "41"},
			awg.Param{Key: "S4", Value: "51"}, awg.Param{Key: "H1", Value: "100-200"},
			awg.Param{Key: "H2", Value: "300-400"}, awg.Param{Key: "H3", Value: "500-600"},
			awg.Param{Key: "H4", Value: "700-800"})},
		{name: "openwrt_awg3", params: openWrtAmneziaParams(awg.TypeAWG3,
			awg.Param{Key: "Jc", Value: "7"}, awg.Param{Key: "Jmin", Value: "60"},
			awg.Param{Key: "Jmax", Value: "140"}, awg.Param{Key: "S1", Value: "12"},
			awg.Param{Key: "S2", Value: "12"}, awg.Param{Key: "S3", Value: "12"},
			awg.Param{Key: "S4", Value: "12"}, awg.Param{Key: "H1", Value: "1"},
			awg.Param{Key: "H2", Value: "2"}, awg.Param{Key: "H3", Value: "3"},
			awg.Param{Key: "H4", Value: "4"},
			awg.Param{Key: "HeaderProtectionKey", Value: "header-protection-key"},
			awg.Param{Key: "ContentPaddingAddition", Value: "0-38"},
			awg.Param{Key: "RekeyAfterTime", Value: "111-129"},
			awg.Param{Key: "RejectAfterTime", Value: "176-193"},
			awg.Param{Key: "RekeyTimeout", Value: "5-6"},
			awg.Param{Key: "KeepaliveTimeout", Value: "10-13"},
			awg.Param{Key: "MaxHandshakeAttempts", Value: "16-19"},
			awg.Param{Key: "RandomTrailers", Value: "on"},
			awg.Param{Key: "DisableCookies", Value: "on"})},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := OpenWrt(tc.params)
			if err != nil {
				t.Fatal(err)
			}
			golden(t, tc.name, got)
		})
	}
}

// SPEC 6.16 T82: выключенные переключатели AWG 3.1 записываются как нули.
func TestOpenWrtAmneziaBooleanOff(t *testing.T) {
	p := openWrtAmneziaParams(awg.TypeAWG3,
		awg.Param{Key: "RandomTrailers", Value: "off"},
		awg.Param{Key: "DisableCookies", Value: "off"})
	got, err := OpenWrt(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"network.krot.awg_random_trailers='0'", "network.krot.awg_disable_cookies='0'"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
}

// SPEC 6.16 T82: netifd не принимает legacy J1–J3/Itime; значения не теряются молча.
func TestOpenWrtRejectsLegacyAmneziaParam(t *testing.T) {
	for _, key := range []string{"J1", "J2", "J3", "Itime"} {
		p := openWrtAmneziaParams(awg.TypeAWG, awg.Param{Key: key, Value: "1"})
		if _, err := OpenWrt(p); err == nil {
			t.Errorf("OpenWrt accepted legacy parameter %s", key)
		}
	}
}
