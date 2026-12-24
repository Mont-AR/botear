import { describe, expect, it } from 'vitest';
import { filterOptions, moveIndex, normalize } from './combobox';

const options = [
  { value: 'a', label: 'Start: ¡Hola! ¿En qué te ayudo?' },
  { value: 'b', label: 'API call: GET /properties' },
  { value: 'c', label: 'Atención al cliente' },
];

describe('lista con búsqueda', () => {
  it('filtra sin mayúsculas ni tildes, con varias palabras en cualquier orden', () => {
    expect(normalize(' Atención ')).toBe('atencion');
    expect(filterOptions(options, 'ATENCION').map((item) => item.value)).toEqual(['c']);
    expect(filterOptions(options, 'properties get').map((item) => item.value)).toEqual(['b']);
    expect(filterOptions(options, 'nada')).toEqual([]);
    expect(filterOptions(options, '  ')).toBe(options);
  });

  it('se mueve con las flechas y da la vuelta', () => {
    expect(moveIndex(-1, 1, 3)).toBe(0);
    expect(moveIndex(-1, -1, 3)).toBe(2);
    expect(moveIndex(2, 1, 3)).toBe(0);
    expect(moveIndex(0, -1, 3)).toBe(2);
    expect(moveIndex(0, 1, 0)).toBe(-1);
  });
});
