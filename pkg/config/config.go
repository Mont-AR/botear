// Package config lee la configuración común a todos los servicios de Botear.
package config

import (
	"fmt"
	"strings"
)

// EnvMode es la variable de entorno que elige el modo de uso.
const EnvMode = "BOTEAR_MODE"

// Mode es el modo de uso de una instalación.
type Mode string

const (
	ModeLocal Mode = "local"
	ModeCloud Mode = "cloud"
)

// Config reúne los valores comunes de configuración.
type Config struct {
	Mode Mode
}

// Policy describe qué se permite en cada modo.
type Policy struct {
	OpenRegistration      bool
	MultipleOrganizations bool
	Invitations           bool
}

// Load lee la configuración con getenv (normalmente os.Getenv).
// Si BOTEAR_MODE no está definida, el modo es local.
func Load(getenv func(string) string) (Config, error) {
	mode, err := ParseMode(getenv(EnvMode))
	if err != nil {
		return Config{}, err
	}
	return Config{Mode: mode}, nil
}

// ParseMode convierte un texto en Mode. Un texto vacío es local.
func ParseMode(s string) (Mode, error) {
	switch Mode(strings.TrimSpace(s)) {
	case "", ModeLocal:
		return ModeLocal, nil
	case ModeCloud:
		return ModeCloud, nil
	}
	return "", fmt.Errorf("%s inválido: %q (valores permitidos: %s, %s)", EnvMode, s, ModeLocal, ModeCloud)
}

// Policy devuelve el criterio de acceso del modo.
// Local: sin registro abierto ni invitaciones; solo el usuario que usa el servicio.
// Nube: registro abierto, varias organizaciones y miembros por invitación.
func (m Mode) Policy() Policy {
	if m == ModeCloud {
		return Policy{OpenRegistration: true, MultipleOrganizations: true, Invitations: true}
	}
	return Policy{}
}
