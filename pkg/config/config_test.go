package config

import (
	"strings"
	"testing"
)

func env(v string) func(string) string {
	return func(k string) string {
		if k == EnvMode {
			return v
		}
		return ""
	}
}

func TestLoad(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want Mode
	}{{"", ModeLocal}, {"local", ModeLocal}, {"cloud", ModeCloud}, {" cloud ", ModeCloud}} {
		cfg, err := Load(env(tc.in))
		if err != nil || cfg.Mode != tc.want {
			t.Errorf("Load(%q) = %v, %v; quería %v", tc.in, cfg.Mode, err, tc.want)
		}
	}
}

func TestLoadInvalido(t *testing.T) {
	for _, in := range []string{"Cloud", "nube", "prod"} {
		_, err := Load(env(in))
		if err == nil || !strings.Contains(err.Error(), EnvMode) || !strings.Contains(err.Error(), in) {
			t.Errorf("Load(%q): error poco claro: %v", in, err)
		}
	}
}

func TestPolicy(t *testing.T) {
	if got := ModeLocal.Policy(); got != (Policy{}) {
		t.Errorf("local: %+v", got)
	}
	want := Policy{OpenRegistration: true, MultipleOrganizations: true, Invitations: true}
	if got := ModeCloud.Policy(); got != want {
		t.Errorf("cloud: %+v", got)
	}
}
