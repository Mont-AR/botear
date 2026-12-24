import { afterEach, expect, it, vi } from 'vitest';
import { api, ApiError } from './api';
import { store } from './store.svelte';
import type { Snapshot } from './types';

afterEach(() => vi.restoreAllMocks());

// Una lectura pedida antes de cambiar de organización no puede pisar los datos de la nueva.
it('una lectura vieja no pisa la nueva', async () => {
  const of = (name: string) => ({ organization: { name, timeZone: 'UTC' } }) as Snapshot;
  let slow!: (value: Snapshot) => void;
  vi.spyOn(api, 'snapshot')
    .mockReturnValueOnce(new Promise((resolve) => (slow = resolve)))
    .mockResolvedValueOnce(of('nueva'));
  const old = store.refresh();
  await store.refresh();
  slow(of('vieja'));
  await old;
  expect(store.data.organization.name).toBe('nueva');
});

// La respuesta de una sesión que ya terminó no trae sus datos ni echa a quien entró después.
it('lo que se pidió en otra sesión no cuenta', async () => {
  const of = (name: string) => ({ organization: { name, timeZone: 'UTC' } }) as Snapshot;
  let answer!: (value: Snapshot) => void;
  let fail!: (error: unknown) => void;
  vi.spyOn(api, 'snapshot')
    .mockReturnValueOnce(new Promise((resolve) => (answer = resolve)))
    .mockReturnValueOnce(new Promise((_, reject) => (fail = reject)))
    .mockResolvedValueOnce(of('nueva'));
  const data = store.refreshQuietly();
  const error = store.refreshQuietly();
  store.clearSession();
  await store.enter();
  answer(of('vieja'));
  fail(new ApiError('unauthorized', 'vencida'));
  await Promise.all([data, error]);
  expect(store.data.organization.name).toBe('nueva');
  expect(store.screen).toBe('app');
});
