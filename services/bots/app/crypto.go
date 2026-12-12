package app

import "github.com/Mont-AR/botear/pkg/svc"

// Sealer cifra los secretos de los bots. El id del bot va como dato asociado.
type Sealer = svc.Sealer

// NewSealer recibe la clave en hexadecimal (BOTEAR_SECRET_KEY).
var NewSealer = svc.NewSealer
