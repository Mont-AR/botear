package config

import "testing"

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	c, err := Load(env(map[string]string{"BOTEAR_DATABASE_URL": "postgres://x"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Mode != "local" || c.Port != 8080 || c.DBSchema != "example" {
		t.Fatalf("valores por defecto inesperados: %+v", c)
	}
}

func TestLoadErrors(t *testing.T) {
	casos := map[string]map[string]string{
		"sin base":        {},
		"modo inválido":   {"BOTEAR_DATABASE_URL": "postgres://x", "BOTEAR_MODE": "otro"},
		"puerto inválido": {"BOTEAR_DATABASE_URL": "postgres://x", "BOTEAR_PORT": "abc"},
		"schema inválido": {"BOTEAR_DATABASE_URL": "postgres://x", "BOTEAR_DB_SCHEMA": "a;drop"},
	}
	for nombre, e := range casos {
		if _, err := Load(env(e)); err == nil {
			t.Errorf("%s: se esperaba error", nombre)
		}
	}
}
