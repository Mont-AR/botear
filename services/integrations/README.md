# integrations

Conexiones de cada organización a APIs externas, y las llamadas de los pasos de API de los flujos. Es dueño del schema `integrations`.

## Secretos

- Una conexión guarda la URL base, el encabezado de autenticación (por ejemplo `Authorization`) y el secreto, cifrado con AES-256-GCM y la clave `BOTEAR_SECRET_KEY`. El id de la conexión va como dato asociado.
- La API nunca devuelve el secreto: solo `secretSet` dice si está cargado. Guardar con el secreto vacío conserva el anterior; con el encabezado vacío, lo borra.
- Si cambia la URL base hay que volver a cargar el secreto, para que una clave no termine en otro servidor.
- Los registros nunca incluyen la URL ni el secreto.

## Llamadas

`POST /internal/orgs/{org}/api-connections/{id}/call` con `{method, path, body}` la usa el motor (`engine`) cuando un bot de verdad llega a un paso de API. El chat de prueba nunca llama: usa la respuesta de ejemplo del paso.

- Solo `GET` y `POST`, con una ruta relativa a la URL base (sin `//` ni `..`).
- Tiempo máximo de 10 segundos, respuesta de hasta 1 MB y en JSON. No sigue redirecciones.
- La dirección se controla al conectar, después de resolver el DNS. Nunca se llama a loopback, link-local (metadatos de la nube) ni multicast.
- En modo local (`BOTEAR_MODE=local`) se permiten la red privada y http, por ejemplo una API en tu computadora en `http://host.docker.internal:3000`. En modo `cloud`, solo direcciones públicas con https. `BOTEAR_ALLOW_LOCAL_NETWORK=true|false` cambia esa regla.
- Una respuesta que no es 2xx, no es JSON o no llega sale por la salida de error del paso.

## Endpoints

| Endpoint | Para qué |
|---|---|
| `GET /v1/api-connections` | `{connections}` de la organización. Cualquier miembro. |
| `POST /v1/api-connections` | Crea con `{name, baseUrl, authHeader, secret}`. Solo el dueño. |
| `PUT /v1/api-connections/{id}` | Cambia la conexión. Solo el dueño. |
| `PUT /v1/api-connections/{id}/endpoints` | Reemplaza la lista de endpoints `{endpoints, version}`. Con la `endpointsVersion` que se leyó en `version`, responde 409 si la lista cambió mientras tanto. Solo el dueño. |
| `POST /v1/api-connections/{id}/openapi` | Busca el documento OpenAPI (JSON) en `{url}` o, si viene vacía, en la URL base: la URL misma y rutas habituales (`/openapi.json`, `/swagger.json`, `/v3/api-docs`, ...) bajo ella y en la raíz del servidor. Devuelve `{url, document}`; 404 si no lo halla, 422 si lo halla en YAML. Mismas reglas de red que las llamadas; la clave solo va al servidor de la conexión. Solo el dueño. |
| `DELETE /v1/api-connections/{id}` | Borra si ningún flujo la usa (409 si alguno la usa). Solo el dueño. |
| `GET /internal/orgs/{org}/api-connections` | Para `flows`: `{ids}` de las conexiones de la organización. |
| `POST /internal/orgs/{org}/api-connections/{id}/call` | Para `engine`: llama a la API y devuelve `{status, response}`. |

## Variables

`DATABASE_URL`, `BOTEAR_INTERNAL_TOKEN`, `BOTEAR_SECRET_KEY`, `BOTEAR_MODE`, `BOTEAR_ALLOW_LOCAL_NETWORK`, `FLOWS_URL` (por defecto `http://flows:8084`) y `PORT` (por defecto 8087).

## Pruebas

```sh
BOTEAR_TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres go test ./...
```
