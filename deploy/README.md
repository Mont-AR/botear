# Supabase local

Base de desarrollo: PostgreSQL de Supabase en Docker, con un schema y un rol por servicio. Requiere Docker con Compose v2 y `make`.

```sh
make up        # levanta la base (crea deploy/.env desde .env.example si no existe)
make down      # la detiene y conserva los datos
make reset     # borra los datos y la crea de nuevo
make test-db   # prueba que cada rol solo accede a su schema
```

## Conexión

Host `127.0.0.1`, puerto `54322` (`POSTGRES_PORT` en `deploy/.env`), base `postgres`.

| Servicio | Schema | Rol | Variable de la contraseña |
|---|---|---|---|
| users | `users` | `svc_users` | `SVC_USERS_PASSWORD` |
| flows | `flows` | `svc_flows` | `SVC_FLOWS_PASSWORD` |
| bots | `bots` | `svc_bots` | `SVC_BOTS_PASSWORD` |
| engine | `engine` | `svc_engine` | `SVC_ENGINE_PASSWORD` |
| conversations | `conversations` | `svc_conversations` | `SVC_CONVERSATIONS_PASSWORD` |
| connector-telegram | `connector_telegram` | `svc_connector_telegram` | `SVC_CONNECTOR_TELEGRAM_PASSWORD` |
| integrations | `integrations` | `svc_integrations` | `SVC_INTEGRATIONS_PASSWORD` |
| ai | `ai` | `svc_ai` | `SVC_AI_PASSWORD` |

Ejemplo: `psql "postgresql://svc_flows:dev-flows-password@127.0.0.1:54322/postgres"`.
El administrador es `postgres`, con `POSTGRES_PASSWORD`.

## Credenciales

Los valores de `deploy/.env.example` son de ejemplo y solo sirven en local. `deploy/.env` está ignorado por git: cámbialo ahí si quieres otros valores. Nunca subas credenciales reales.

## Reiniciar la base

Los schemas y roles se crean una sola vez, cuando el volumen está vacío. Si cambias contraseñas en `.env` o el script de `initdb/`, ejecuta `make reset`: **borra todos los datos locales**.

## Alcance

Esta fase levanta solo PostgreSQL (imagen de Supabase). Supabase Auth y el resto de su stack se agregan con el issue de autenticación.
