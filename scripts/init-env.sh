#!/bin/sh
# Crea .env (u otro archivo, si se pasa como argumento) con claves aleatorias si todavía no existe.
# Si ya existe no lo pisa: solo agrega las claves de servicios nuevos que le falten.
set -eu
# El archivo tiene las claves: solo lo lee quien lo crea.
umask 077
cd "$(dirname "$0")/.."
out=${1:-.env}
random() { od -An -N"$1" -tx1 /dev/urandom | tr -d ' \n'; }

# Contraseñas de la base, una por servicio. Al sumar un servicio con base, agregarlo acá.
db_passwords="USERS FLOWS BOTS CONVERSATIONS INTEGRATIONS AI"

if [ -f "$out" ]; then
  chmod 600 "$out"
  for name in $db_passwords; do
    if ! grep -q "^${name}_DB_PASSWORD=" "$out"; then
      echo "${name}_DB_PASSWORD=$(random 16)" >> "$out"
      echo "Se agregó ${name}_DB_PASSWORD a $out."
    fi
  done
  exit 0
fi

key=$(random 32)
{
  cat <<ENV
# Generado por scripts/init-env.sh. No lo subas al repositorio.
BOTEAR_MODE=local
BOTEAR_PORT=8080
# URL pública con HTTPS, si la hay. Vacía: Telegram se consulta cada pocos segundos.
BOTEAR_PUBLIC_URL=
BOTEAR_INTERNAL_TOKEN=$(random 24)
# Clave para cifrar los secretos de bots y conexiones (32 bytes en hexadecimal).
# Si se pierde, hay que volver a cargar los secretos.
BOTEAR_SECRET_KEY=$key
POSTGRES_PASSWORD=$(random 16)
ENV
  for name in $db_passwords; do
    echo "${name}_DB_PASSWORD=$(random 16)"
  done
} > "$out"
echo "Se creó $out con claves nuevas."
