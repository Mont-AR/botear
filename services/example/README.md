# Plantilla de servicio Go

Servicio de ejemplo que sirve de base para todo servicio nuevo de Botear.

## Qué incluye

- Módulo Go propio (`go.mod`), solo biblioteca estándar y `pgx`.
- Configuración únicamente por variables de entorno:

  | Variable | Por defecto | Uso |
  |---|---|---|
  | `BOTEAR_MODE` | `local` | `local` o `cloud` |
  | `BOTEAR_PORT` | `8080` | Puerto HTTP |
  | `BOTEAR_DATABASE_URL` | (obligatoria) | URL de PostgreSQL |
  | `BOTEAR_DB_SCHEMA` | `example` | Schema del servicio (`search_path`) |

- `GET /healthz`: responde `200` si la base responde y `503` si no.
- Registros JSON con `correlation_id` (se toma de `X-Correlation-ID` o se genera).
- Apagado ordenado con `SIGINT`/`SIGTERM`.
- `Dockerfile` y entrada en el `docker-compose.yml` de la raíz.

## Probarlo

Desde la raíz del repositorio (requiere Docker):

```sh
make up
curl localhost:8080/healthz
make down
```

Pruebas, sin Docker: `make test` (`go vet ./...` y `go test ./...`).

## Crear un servicio nuevo

1. `cp -r services/example services/<nombre>`.
2. Cambia el módulo en `go.mod` y los imports (`github.com/Mont-AR/botear/services/<nombre>`).
3. Cambia el valor por defecto de `BOTEAR_DB_SCHEMA`, y en `db/init.sql` el rol y el schema: el rol solo debe acceder a su schema.
4. Agrega el servicio y su `init.sql` al `docker-compose.yml`, con otro puerto.
5. Agrega sus pruebas al objetivo `test` del `Makefile`.
