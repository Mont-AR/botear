#!/bin/sh
# Crea .env (u otro archivo, si se pasa como argumento) con claves aleatorias si todavía no existe.
# No pisa un archivo existente.
set -eu
cd "$(dirname "$0")/.."
out=${1:-.env}
if [ -f "$out" ]; then
  exit 0
fi
random() { od -An -N"$1" -tx1 /dev/urandom | tr -d ' \n'; }
key=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
cat > "$out" <<ENV
# Generado por scripts/init-env.sh. No lo subas al repositorio.
BOTEAR_MODE=local
BOTEAR_PORT=8080
# URL pública con HTTPS, si la hay. Vacía: Telegram se consulta cada pocos segundos.
BOTEAR_PUBLIC_URL=
BOTEAR_INTERNAL_TOKEN=$(random 24)
# Clave para cifrar los secretos de los bots (32 bytes en hexadecimal). Si se pierde, hay que volver a cargar los secretos.
BOTEAR_SECRET_KEY=$key
POSTGRES_PASSWORD=$(random 16)
USERS_DB_PASSWORD=$(random 16)
FLOWS_DB_PASSWORD=$(random 16)
BOTS_DB_PASSWORD=$(random 16)
CONVERSATIONS_DB_PASSWORD=$(random 16)
ENV
echo "Se creó $out con claves nuevas."
