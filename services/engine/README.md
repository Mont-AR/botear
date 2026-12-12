# engine

Valida flujos y calcula la respuesta a cada mensaje. No guarda estado: quien llama envía el flujo y el estado de la conversación. Tampoco habla con servicios de mensajería ni hace pedidos de red; las llamadas a APIs pasan por la interfaz `flow.Caller`.

- Formato: [`contracts/flow/v1.md`](../../contracts/flow/v1.md)
- API: [`contracts/engine.openapi.yaml`](../../contracts/engine.openapi.yaml)
- Especificación del comportamiento: las pruebas de `flow/flow_test.go`, tomadas de `frontend/src/lib/mock/engine.test.ts`.

## Cómo levantarlo

```sh
cd services/engine
go run ./cmd/engine        # escucha en :8081, o en PORT
```

```sh
curl -s localhost:8081/v1/flows/step -d '{
  "flow": {"schemaVersion":1,"start":"inicio","nodes":{
    "inicio":{"message":"Hola","options":[{"label":"Horarios","next":"h"}],"position":{"x":0,"y":0}},
    "h":{"message":"De 9 a 18","options":[],"position":{"x":0,"y":0}}}},
  "state": {"nodeId": null},
  "input": "hola"
}'
```

## Pruebas

```sh
go vet ./... && go test ./...
```

## Pendiente

- Llamadas reales a APIs a través del servicio `integrations` (hoy solo `sample`, `empty` y `error`).
- Nodos de IA (clasificador y LLM) a través del servicio `ai`.
- Límite de 64 KB de variables por conversación.
