#!/bin/sh
# Prueba de punta a punta con Docker: instala Botear en un proyecto aparte con un Telegram simulado,
# recorre los criterios, reinicia todo para ver que los datos quedan guardados y después lo borra.
# No toca la instalación de `make up`. Con KEEP=1 deja los contenedores levantados para mirarlos.
set -eu
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
env_file="$tmp/e2e.env"
./scripts/init-env.sh "$env_file" >/dev/null
compose() { docker compose --env-file "$env_file" -f deploy/docker-compose.yml -f deploy/docker-compose.e2e.yml "$@"; }
cleanup() {
  status=$?
  if [ "$status" -ne 0 ]; then compose logs --no-color --tail 40 conversations bots integrations ai engine connector-telegram connector-whatsapp >&2 || true; fi
  if [ "${KEEP:-0}" != "1" ]; then compose --profile e2e down -v --remove-orphans >/dev/null 2>&1 || true; fi
  rm -rf "$tmp"
  exit "$status"
}
trap cleanup EXIT INT TERM

echo "==> Construyendo y levantando (proyecto botear-e2e)"
compose --profile e2e build --quiet
compose up -d --quiet-pull
echo "==> Fase 1: crear"
compose run --rm e2e -fase crear
echo "==> Reiniciando todos los servicios de Botear y la base"
# El Telegram simulado no se reinicia: guarda su estado en memoria, como Telegram lo guarda en sus servidores.
compose restart postgres users flows bots conversations integrations ai engine connector-telegram connector-whatsapp gateway
echo "==> Fase 2: verificar"
compose run --rm e2e -fase verificar
echo "==> Fase 3: WhatsApp, con una URL pública"
# WhatsApp solo entrega por webhook. El bot de Telegram ya quedó en modo consulta y sigue igual.
BOTEAR_PUBLIC_URL=https://botear.example compose up -d --no-deps bots
compose run --rm e2e -fase whatsapp
echo "==> Todo pasó."
