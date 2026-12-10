package config

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
)

type Config struct {
	Mode        string
	Port        int
	DatabaseURL string
	DBSchema    string
}

var schemaName = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// Load lee la configuración solo desde variables de entorno.
func Load(getenv func(string) string) (Config, error) {
	c := Config{
		Mode:        valueOr(getenv("BOTEAR_MODE"), "local"),
		DatabaseURL: getenv("BOTEAR_DATABASE_URL"),
		DBSchema:    valueOr(getenv("BOTEAR_DB_SCHEMA"), "example"),
	}
	port, err := strconv.Atoi(valueOr(getenv("BOTEAR_PORT"), "8080"))
	if err != nil || port < 1 || port > 65535 {
		return Config{}, fmt.Errorf("BOTEAR_PORT inválido: %q", getenv("BOTEAR_PORT"))
	}
	c.Port = port

	if c.Mode != "local" && c.Mode != "cloud" {
		return Config{}, fmt.Errorf("BOTEAR_MODE debe ser local o cloud, no %q", c.Mode)
	}
	if c.DatabaseURL == "" {
		return Config{}, errors.New("BOTEAR_DATABASE_URL es obligatoria")
	}
	if !schemaName.MatchString(c.DBSchema) {
		return Config{}, fmt.Errorf("BOTEAR_DB_SCHEMA inválido: %q", c.DBSchema)
	}
	return c, nil
}

func LoadFromOS() (Config, error) { return Load(os.Getenv) }

func valueOr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
