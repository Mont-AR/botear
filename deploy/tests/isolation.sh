#!/bin/bash
# Comprueba que cada rol lee y escribe su schema y no puede leer el de otro.
# Uso: deploy/tests/isolation.sh (con la base levantada)
set -uo pipefail

cd "$(dirname "$0")/.."
set -a; . ./.env; set +a

SERVICES="users flows bots engine conversations connector_telegram integrations ai"
fail=0

run() { # run <servicio> <sql>
  local var="SVC_$(echo "$1" | tr '[:lower:]' '[:upper:]')_PASSWORD"
  docker compose exec -T -e PGPASSWORD="${!var}" db \
    psql -h localhost -v ON_ERROR_STOP=1 -U "svc_$1" -d postgres -qtA -c "$2" 2>&1
}

for svc in $SERVICES; do
  out=$(run "$svc" "CREATE TABLE IF NOT EXISTS $svc.prueba (id int); INSERT INTO $svc.prueba VALUES (1); SELECT count(*) FROM $svc.prueba;")
  if [ $? -ne 0 ]; then echo "FALLA: svc_$svc no puede usar su schema: $out"; fail=1; else echo "ok: svc_$svc lee y escribe $svc"; fi

  for other in $SERVICES; do
    [ "$other" = "$svc" ] && continue
    out=$(run "$svc" "SELECT * FROM $other.prueba;")
    if [ $? -eq 0 ]; then echo "FALLA: svc_$svc leyó $other"; fail=1
    elif ! grep -q "permission denied" <<<"$out"; then echo "FALLA: svc_$svc contra $other dio un error inesperado: $out"; fail=1
    else echo "ok: svc_$svc no puede leer $other"; fi
  done
done

for svc in $SERVICES; do run "$svc" "DROP TABLE IF EXISTS $svc.prueba;" >/dev/null; done

exit $fail
