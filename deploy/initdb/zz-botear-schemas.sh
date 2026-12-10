#!/bin/bash
# Crea un schema y un rol por servicio. Solo corre cuando el volumen de datos está vacío.
set -euo pipefail

SERVICES="users flows bots engine conversations connector_telegram integrations ai"

for svc in $SERVICES; do
  var="SVC_$(echo "$svc" | tr '[:lower:]' '[:upper:]')_PASSWORD"
  password="${!var:?falta $var}"
  psql -v ON_ERROR_STOP=1 -U postgres -d "$POSTGRES_DB" \
    -v role="svc_$svc" -v schema="$svc" -v password="$password" <<'SQL'
CREATE ROLE :"role" LOGIN PASSWORD :'password' NOSUPERUSER NOCREATEDB NOCREATEROLE;
CREATE SCHEMA :"schema" AUTHORIZATION :"role";
ALTER ROLE :"role" SET search_path = :"schema";
SQL
done

# Ningún servicio debe usar el schema public ni entrar a schemas ajenos.
psql -v ON_ERROR_STOP=1 -U postgres -d "$POSTGRES_DB" <<'SQL'
REVOKE ALL ON SCHEMA public FROM PUBLIC;
SQL
