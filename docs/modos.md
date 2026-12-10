# Modos de uso: `local` y `cloud`

Un solo código, dos modos. Se elige con la variable de entorno `BOTEAR_MODE` (ver `.env.example`). Criterio definido en `docs/PRD.md`, sección 10.

| | `local` | `cloud` |
|---|---|---|
| Registro abierto | No | Sí |
| Usuarios | Solo el que usa el servicio, dueño de su organización | Cualquiera que se registre |
| Organizaciones | Una | Varias |
| Miembros | Sin invitaciones | Por invitación |
| Correo | No obligatorio | — |

## Configuración

- `BOTEAR_MODE=local|cloud`. Si no se define, el modo es `local`.
- Cualquier otro valor (incluidas mayúsculas, como `Cloud`) hace fallar el arranque con un mensaje que indica el valor recibido y los permitidos.

## Código

- `pkg/config`: lee la configuración (`config.Load(os.Getenv)`) y expone `Mode.Policy()` con el criterio de cada modo. Los servicios consultan la política, no comparan cadenas.
- `services/example`: servicio de ejemplo; `GET /healthz` devuelve `{"status":"ok","mode":"<modo>"}`.

El registro, las invitaciones y las organizaciones todavía no están implementados: por ahora solo existen la configuración y el criterio.

## Pruebas

```sh
cd pkg/config && go vet ./... && go test ./...
cd services/example && go vet ./... && go test ./...
```
