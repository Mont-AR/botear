package oauth

import (
	"strings"
	"testing"
)

func TestVueltasDeApps(t *testing.T) {
	for _, c := range []struct {
		registered, requested string
		want                  bool
	}{
		{"https://a.example/cb", "https://a.example/cb", true},
		{"https://a.example/cb", "https://a.example/cb2", false},
		{"https://a.example:8443/cb", "https://a.example:9443/cb", false},
		{"http://127.0.0.1/cb", "http://127.0.0.1:49152/cb", true},
		{"http://localhost:3000/cb", "http://localhost:4000/cb", true},
		{"http://127.0.0.1/cb", "http://127.0.0.1:49152/otra", false},
		{"http://127.0.0.1/cb", "http://localhost:49152/cb", false},
	} {
		if got := redirectMatches(c.registered, c.requested); got != c.want {
			t.Errorf("%s ↔ %s = %v", c.registered, c.requested, got)
		}
	}
	if redirectTarget("cursor://anysphere.cursor-retrieval/cb") != "cursor://anysphere.cursor-retrieval" || redirectTarget("com.example.app:/cb") != "the app com.example.app" {
		t.Error("cómo se nombra la vuelta de una app instalada")
	}
	const base = "https://botear.example"
	for _, r := range []string{"", "https://botear.example/mcp", "https://Botear.Example:443/mcp/", "HTTPS://botear.example/mcp"} {
		if !sameResource(base, r) {
			t.Errorf("recurso %q", r)
		}
	}
	if sameResource(base, "https://botear.example:8443/mcp") || sameResource(base, "https://botear.example/otro") {
		t.Error("aceptó otro recurso")
	}
	got := redirectWith(base, "https://app.example/cb?b=1&a=x%2Fy", "s", map[string]string{"code": "c"})
	if !strings.HasPrefix(got, "https://app.example/cb?b=1&a=x%2Fy&") || !strings.Contains(got, "code=c") || !strings.Contains(got, "state=s") {
		t.Errorf("la vuelta cambió la parte registrada: %s", got)
	}
}

func TestNombreYVueltaNoEnganan(t *testing.T) {
	for in, want := range map[string]string{
		"Claude":                         "Claude",
		"  Mi\tapp \n ñandú ":            "Mi app ñandú",
		"Claude\n\nVerified \u202egro.x": "Claude Verified gro.x",
		"a\x00\u200bb":                   "ab",
		"\u200b\n":                       "MCP client",
		strings.Repeat("ñ", 150):         strings.Repeat("ñ", MaxClientNameLength),
	} {
		if got := cleanName(in); got != want {
			t.Errorf("%q quedó %q", in, got)
		}
	}
	for uri, want := range map[string]bool{
		"https://claude.ai/cb": true, "https://xn--clude-4ve.ai/cb": true, "https://claude.ai/señal": true,
		"https://cl\u0430ude.ai/cb": false, "https://cl%D0%B0ude.ai/cb": false, "app://cl\u0430ude/cb": false, "https://:443/cb": false,
	} {
		if got := validRedirect(uri); got != want {
			t.Errorf("%q: %v", uri, got)
		}
	}
}

func TestLosTokensSiguientesDependenDelTokenYDeLaSal(t *testing.T) {
	a := nextPair("bor_a", []byte("sal"))
	if b := nextPair("bor_a", []byte("sal")); a.access != b.access || a.refresh != b.refresh {
		t.Error("con la misma sal no repite los tokens")
	}
	if a.access[len(AccessTokenPrefix):] == a.refresh[len(RefreshTokenPrefix):] {
		t.Error("el acceso y la renovación son el mismo secreto")
	}
	for _, otro := range []tokenPair{nextPair("bor_b", []byte("sal")), nextPair("bor_a", []byte("otra"))} {
		if otro.access == a.access || otro.refresh == a.refresh {
			t.Error("dio los mismos tokens con otro token u otra sal")
		}
	}
}
