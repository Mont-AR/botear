# Botear: frontend

Interfaz de Botear en Svelte 5 y Svelte Flow. Hoy es una demo: funciona con datos simulados, sin autenticación y sin conexión con Meta.

## Cómo correrlo

```sh
npm install
npm run dev
```

| Comando | Qué hace |
|---|---|
| `npm run dev` | Levanta la demo en modo desarrollo |
| `npm run build` | Genera los archivos estáticos en `dist/` |
| `npm test` | Prueba las reglas de los flujos |
| `npm run check` | Revisa los tipos |

## Cómo está armado

- `src/pages/` y `src/lib/components/`: pantallas y componentes.
- `src/lib/api.ts`: única puerta hacia el backend. Cada función indica el endpoint que la reemplaza.
- `src/lib/services.ts`: registro de servicios (hoy, solo Meta). Los campos de conexión y las etiquetas salen de ahí.
- `src/lib/mock/`: backend simulado, motor de flujos y datos de ejemplo. Como Botear local, es para una sola persona. Los datos quedan en `localStorage`.
- `src/edition/`: lo que cambia entre versiones de Botear (las cuentas). `types.ts` es el contrato; otra versión pone lo suyo con el alias `$edition` de Vite.

## Para conectar el backend real

1. Reemplazar las llamadas de `src/lib/api.ts` por `fetch`.
2. Mover las reglas de `src/lib/mock/engine.ts` y sus pruebas a `flows`. Allí es donde deben quedar, según `PROYECTO.md`.
3. Traer la validación del editor desde la API.
4. Quitar `api.demo`, el selector de usuario y la barra "Simular", y borrar `src/lib/mock/`.
