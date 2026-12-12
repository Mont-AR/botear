#!/bin/sh
# Crea un rol y un schema por servicio. Cada rol solo puede usar su schema.
# Lo ejecuta la imagen de PostgreSQL la primera vez que crea la base.
set -eu

create() {
  name="$1"
  password="$2"
  psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<SQL
CREATE ROLE ${name}_svc LOGIN PASSWORD '${password}';
CREATE SCHEMA ${name} AUTHORIZATION ${name}_svc;
ALTER ROLE ${name}_svc SET search_path = ${name};
REVOKE ALL ON SCHEMA public FROM ${name}_svc;
SQL
}

create users "$USERS_DB_PASSWORD"
create flows "$FLOWS_DB_PASSWORD"
create bots "$BOTS_DB_PASSWORD"
create conversations "$CONVERSATIONS_DB_PASSWORD"
