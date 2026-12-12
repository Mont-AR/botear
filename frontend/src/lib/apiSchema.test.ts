import { describe, expect, it } from 'vitest';
import { detectOpenApi, inferSchema, schemaExample, schemaFields, schemaSummary, inferResponse } from './apiSchema';

const openapi = (paths: unknown, extra: object = {}) => JSON.stringify({ openapi: '3.1.0', paths, ...extra });
const get = (schema: unknown, code = '200') => ({
  get: { responses: { [code]: { description: 'OK', content: { 'application/json': { schema } } } } },
});

describe('inferSchema', () => {
  it('reconoce cada tipo', () => {
    expect(inferSchema('a')).toEqual({ type: 'string' });
    expect(inferSchema(1)).toEqual({ type: 'number' });
    expect(inferSchema(false)).toEqual({ type: 'boolean' });
    expect(inferSchema(null)).toEqual({ type: 'null' });
    expect(inferSchema([])).toEqual({ type: 'array', items: { type: 'unknown' } });
  });

  it('une los elementos de una lista', () => {
    const schema = inferSchema([{ a: 1, b: null }, { a: 2, b: 'x', c: true }]);
    expect(schema).toEqual({
      type: 'array',
      items: {
        type: 'object',
        fields: [
          { name: 'a', schema: { type: 'number' } },
          { name: 'b', schema: { type: 'string' } },
          { name: 'c', schema: { type: 'boolean' } },
        ],
      },
    });
    expect(inferSchema([1, 'a'])).toEqual({ type: 'array', items: { type: 'unknown' } });
  });

  it('corta lo demasiado profundo', () => {
    let deep: unknown = 'x';
    for (let i = 0; i < 50; i++) deep = [deep];
    expect(() => JSON.stringify(inferSchema(deep))).not.toThrow();
    expect(JSON.stringify(inferSchema(deep)).length).toBeLessThan(400);
  });

  it('una clave __proto__ es un campo más', () => {
    const schema = inferResponse('{"__proto__": {"x": 1}}');
    expect(schemaFields(schema)[0].name).toBe('__proto__');
    expect(({} as Record<string, unknown>).x).toBeUndefined();
  });
});

describe('cómo se muestra', () => {
  it('resume el tipo', () => {
    expect(schemaSummary(null)).toBe('Not specified');
    expect(schemaSummary({ type: 'object', fields: [] })).toBe('object');
    expect(schemaSummary(inferSchema(['a']))).toBe('array of strings');
    expect(schemaSummary(inferSchema([{ a: 1 }]))).toBe('array of objects');
    expect(schemaSummary(inferSchema([]))).toBe('array');
    expect(schemaSummary({ type: 'unknown' })).toBe('any');
  });

  it('lista los campos con su nivel', () => {
    expect(schemaFields(inferSchema({ items: [{ title: 'a' }], total: 1 }))).toEqual([
      { name: 'items', type: 'array of objects', depth: 0 },
      { name: 'title', type: 'string', depth: 1 },
      { name: 'total', type: 'number', depth: 0 },
    ]);
    expect(schemaFields(null)).toEqual([]);
  });

  it('el ejemplo de una forma vuelve a dar la misma forma', () => {
    const schema = inferSchema({ items: [{ title: 'a', rooms: 2, ok: true, none: null }], tags: ['x'], empty: [] });
    expect(inferResponse(schemaExample(schema))).toEqual(schema);
    expect(schemaExample(null)).toBe('');
  });
});

describe('detectOpenApi', () => {
  it('lee GET y POST, y cuenta los demás', () => {
    const { endpoints, skipped } = detectOpenApi(
      openapi({
        '/a': { ...get({ type: 'string' }), post: { summary: 'Crear', responses: {} }, delete: { responses: {} } },
      }),
    );
    expect(endpoints.map((item) => `${item.method} ${item.path} ${item.description}`)).toEqual(['GET /a ', 'POST /a Crear']);
    expect(endpoints[0].response).toEqual({ type: 'string' });
    expect(endpoints[1].response).toBeNull();
    expect(skipped).toBe(1);
  });

  it('resuelve referencias, integer y tipos con null', () => {
    const { endpoints } = detectOpenApi(
      openapi(
        { '/a': get({ type: 'array', items: { $ref: '#/components/schemas/P' } }) },
        { components: { schemas: { P: { type: 'object', properties: { id: { type: 'integer' }, name: { type: ['string', 'null'] } } } } } },
      ),
    );
    expect(schemaFields(endpoints[0].response)).toEqual([
      { name: 'id', type: 'number', depth: 0 },
      { name: 'name', type: 'string', depth: 0 },
    ]);
  });

  it('une allOf y no inventa con oneOf', () => {
    const { endpoints } = detectOpenApi(
      openapi({
        '/a': get({ allOf: [{ type: 'object', properties: { a: { type: 'string' } } }, { type: 'object', properties: { b: { type: 'number' } } }] }),
        '/b': get({ oneOf: [{ type: 'string' }, { type: 'number' }] }),
      }),
    );
    expect(schemaFields(endpoints[0].response).map((item) => item.name)).toEqual(['a', 'b']);
    expect(endpoints[1].response).toEqual({ type: 'unknown' });
  });

  it('entiende Swagger 2 y las respuestas 2xx que no son 200', () => {
    const { endpoints } = detectOpenApi(
      JSON.stringify({ swagger: '2.0', paths: { '/a': { get: { responses: { '201': { schema: { type: 'boolean' } }, '404': { schema: { type: 'string' } } } } } } }),
    );
    expect(endpoints[0].response).toEqual({ type: 'boolean' });
  });

  it('sin JSON en la respuesta queda sin especificar', () => {
    const { endpoints } = detectOpenApi(openapi({ '/a': { get: { responses: { '200': { content: { 'text/plain': { schema: { type: 'string' } } } } } } } }));
    expect(endpoints[0].response).toBeNull();
  });

  it('ajusta las rutas a la URL base de la conexión', () => {
    const paths = (doc: string, place: { baseUrl?: string; documentUrl?: string }) => detectOpenApi(doc, place).endpoints.map((item) => item.path);
    // Rutas que ya incluyen la ruta base.
    expect(paths(openapi({ '/api/v2/pokemon': get({ type: 'string' }) }), { baseUrl: 'https://h.example/api/v2' })).toEqual(['/pokemon']);
    // `servers` con una ruta que la conexión no tiene.
    const withServer = openapi({ '/props': get({ type: 'string' }) }, { servers: [{ url: '/api/v1' }] });
    expect(paths(withServer, { baseUrl: 'https://h.example', documentUrl: 'https://h.example/openapi.json' })).toEqual(['/api/v1/props']);
    expect(paths(withServer, { baseUrl: 'https://h.example/api/v1', documentUrl: 'https://h.example/openapi.json' })).toEqual(['/props']);
    // Otro servidor, o sin datos de la conexión: queda igual.
    const elsewhere = openapi({ '/props': get({ type: 'string' }) }, { servers: [{ url: 'https://other.example/v1' }] });
    expect(paths(elsewhere, { baseUrl: 'https://h.example' })).toEqual(['/props']);
    expect(paths(withServer, {})).toEqual(['/props']);
    // Swagger 2 usa basePath.
    const swagger = JSON.stringify({ swagger: '2.0', basePath: '/v2', paths: { '/a': { get: { responses: {} } } } });
    expect(paths(swagger, { baseUrl: 'https://h.example' })).toEqual(['/v2/a']);
  });

  it('termina con referencias circulares', () => {
    const { endpoints } = detectOpenApi(
      openapi(
        { '/a': get({ $ref: '#/components/schemas/N' }) },
        { components: { schemas: { N: { type: 'object', properties: { next: { $ref: '#/components/schemas/N' } } } } } },
      ),
    );
    expect(schemaFields(endpoints[0].response)).toEqual([{ name: 'next', type: 'any', depth: 0 }]);
  });

  it('termina con referencias que crecen en cadena', () => {
    const schemas: Record<string, unknown> = { S0: { type: 'string' } };
    for (let i = 1; i < 30; i++) {
      schemas[`S${i}`] = { type: 'object', properties: { a: { $ref: `#/components/schemas/S${i - 1}` }, b: { $ref: `#/components/schemas/S${i - 1}` } } };
    }
    const started = Date.now();
    const { endpoints } = detectOpenApi(openapi({ '/a': get({ $ref: '#/components/schemas/S29' }) }, { components: { schemas } }));
    expect(endpoints).toHaveLength(1);
    expect(Date.now() - started).toBeLessThan(2000);
  });

  it('no sigue referencias externas ni a prototipos', () => {
    const { endpoints } = detectOpenApi(
      openapi({
        '/a': get({ $ref: 'https://evil.example.com/schema.json' }),
        '/b': get({ $ref: '#/__proto__/toString' }),
      }),
    );
    expect(endpoints.map((item) => item.response)).toEqual([{ type: 'unknown' }, { type: 'unknown' }]);
  });

  it('omite rutas fuera de la conexión', () => {
    const { endpoints } = detectOpenApi(openapi({ '/ok': get({ type: 'string' }), '//evil.com': get({ type: 'string' }), '/a/../b': get({ type: 'string' }) }));
    expect(endpoints.map((item) => item.path)).toEqual(['/ok']);
  });

  it('rechaza lo que no sea un documento OpenAPI con endpoints', () => {
    expect(() => detectOpenApi('nope')).toThrow('valid JSON');
    expect(() => detectOpenApi('{"paths":{}}')).toThrow('OpenAPI');
    expect(() => detectOpenApi('[]')).toThrow('OpenAPI');
    expect(() => detectOpenApi(openapi({}))).toThrow('any endpoints');
    expect(() => detectOpenApi(' '.repeat(1_000_001))).toThrow('1 MB');
  });
});
