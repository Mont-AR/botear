#!/bin/sh
# Crea o actualiza un rol y un schema por servicio. Cada rol solo puede usar su schema.
# Lo corre el servicio db-setup de docker compose en cada `make up`: así una instalación
# existente recibe los schemas de los servicios nuevos. Se puede correr varias veces.
set -eu

create() {
  name="$1"
  password="$2"
  psql -v ON_ERROR_STOP=1 --quiet --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<SQL
SET client_min_messages = warning;
DO \$\$ BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = '${name}_svc') THEN
    CREATE ROLE ${name}_svc LOGIN;
  END IF;
END \$\$;
ALTER ROLE ${name}_svc WITH LOGIN PASSWORD '${password}';
CREATE SCHEMA IF NOT EXISTS ${name} AUTHORIZATION ${name}_svc;
ALTER ROLE ${name}_svc SET search_path = ${name};
REVOKE ALL ON SCHEMA public FROM ${name}_svc;
SQL
}

create users "$USERS_DB_PASSWORD"
create flows "$FLOWS_DB_PASSWORD"
create bots "$BOTS_DB_PASSWORD"
create conversations "$CONVERSATIONS_DB_PASSWORD"
create integrations "$INTEGRATIONS_DB_PASSWORD"
create ai "$AI_DB_PASSWORD"
echo "Schemas listos."
