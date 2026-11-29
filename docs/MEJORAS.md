# Mejoras propuestas

## Contexto
Análisis del proyecto al 2026-11-29 y mejoras posibles. Estado actual:
- `PROYECTO.md` es un documento de diseño muy completo (RF, arquitectura Hono + SQLite/D1, modelo de datos, motor de flujos, Meta, plan de 11 pasos).
- Solo existe `frontend/` (Svelte 5 + Svelte Flow, ~7.700 líneas): demo con backend simulado en `src/lib/mock/` y `localStorage`, sin autenticación. No existen `app.ts`, `runtime/`, `migrations/`, `sender/` ni `flows/`.
- Lo bueno: `src/lib/api.ts` es la única puerta al backend, y cada función ya documenta su endpoint; el motor (`mock/engine.ts`) es puro y tiene pruebas; hay buena accesibilidad básica (aria-labels, aria-live).

## Mejoras propuestas (por prioridad)

### 1. Arrancar el backend extrayendo lo que ya está probado (mayor impacto)
El paso 1 y 2 del plan de trabajo están sin empezar, pero la lógica ya existe en el mock.
- Crear `package.json` raíz con workspaces (`frontend`, raíz para el backend) y `npm start` → cumple RF-18.
- Mover `frontend/src/lib/mock/engine.ts` + `engine.test.ts` a `flows/engine.ts` tal cual (no depende del DOM; solo importa `flowPorts` de `lib/flow.ts` y tipos de `lib/types.ts`, que también pasan a `flows/`). El frontend importa tipos desde `flows` (permitido por la sección 3).
- `apiSchema.ts` (detección OpenAPI) también es lógica de servicio: va a `flows/`.
- `mock/backend.ts` es en la práctica la especificación de los handlers: sus reglas de permisos y sus tests (`backend.test.ts`, 655 líneas) se pueden reusar como suite de contrato contra las rutas de Hono.

### 2. Tests de contrato compartidos entre mock y backend real
Parametrizar `backend.test.ts` para correr contra el mock y contra la app Hono (con SQLite en memoria). Garantiza que reemplazar `api.ts` por `fetch` no cambie comportamiento.

### 3. Fijar la versión de Node
`PROYECTO.md` §4.3 dice que `node:sqlite` se probó en Node 26; el entorno de desarrollo actual tiene Node 24.21. Decidir `node:sqlite` vs `better-sqlite3` y declarar `"engines"` + `.nvmrc`. Sin esto, "`npm install && npm start`" puede fallar en la primera instalación de un usuario.

### 4. Guard de cambios sin guardar en el editor
`pages/FlowEditor.svelte:33` ya calcula `dirty`, pero no hay protección: cambiar de ruta (hash) o cerrar la pestaña pierde los cambios. Agregar `beforeunload` y un chequeo en `router.go`/`hashchange` que pida confirmación (con el `Modal` existente).

### 5. CI mínima
No hay `.github/workflows`. Un workflow con `npm ci`, `npm run check`, `npm test` y `npm run build`. Para un repo público, también es la señal de calidad para quien lo descarga.

### 6. Pequeñas deudas técnicas
- `frontend/vite.config.ts` usa `as never` para meter `test`: usar `defineConfig` de `vitest/config` y quitar el cast.
- El límite de 64 KB de `variables` (§6, §7) no se aplica en `engine.ts`: agregarlo al motor ahora, así viaja con él al backend.
- Sin linter/formatter: sumar Prettier (+ `prettier-plugin-svelte`) para mantener consistencia con colaboradores externos.
- README raíz: hoy solo existe `PROYECTO.md` (en español, interno, con referencias a Rizzo/Montar). Para el repo público conviene un `README.md` corto (qué es, cómo levantarlo) y mover el contexto de la instalación propia (§8 "App compartida con Rizzo", §9) a un doc aparte.

### 7. Producto (para después del MVP)
- Undo/redo en el editor de flujos.
- Que el nodo `api` permita elegir un endpoint detectado (hoy los endpoints son informativos, §7 "Límites").
- Botones/listas interactivas de WhatsApp (el adaptador de Rizzo ya los tiene, §11).

## Recomendación de orden
3 → 1 → 2 → 5, y 4/6 en paralelo porque son chicas e independientes. 7 queda fuera del alcance del App Review.

## Verificación (cuando se implemente)
- `cd frontend && npm run check && npm test && npm run build` siguen pasando tras mover `engine.ts`/`apiSchema.ts`.
- `npm install && npm start` desde la raíz en una carpeta limpia levanta el servidor y sirve la SPA.
- Suite de contrato verde contra mock y contra Hono + SQLite en memoria.
- Editor: editar un flujo, navegar a otra sección → aparece la confirmación.
