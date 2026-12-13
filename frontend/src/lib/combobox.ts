// Lógica de las listas con búsqueda (components/Combobox.svelte), aparte para probarla.

export interface ComboOption<T extends string = string> {
  value: T;
  label: string;
}

/** Para comparar sin mayúsculas ni tildes: "Atención" coincide con "atencion". */
export function normalize(text: string): string {
  return text.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase().trim();
}

/** Las opciones que tienen todas las palabras buscadas, en cualquier orden. */
export function filterOptions<T extends ComboOption>(options: T[], query: string): T[] {
  const words = normalize(query).split(/\s+/).filter(Boolean);
  if (words.length === 0) return options;
  return options.filter((option) => {
    const label = normalize(option.label);
    return words.every((word) => label.includes(word));
  });
}

/** La siguiente opción al moverse con las flechas, dando la vuelta en los extremos. */
export function moveIndex(current: number, delta: number, count: number): number {
  if (count === 0) return -1;
  if (current < 0) return delta > 0 ? 0 : count - 1;
  return (current + delta + count) % count;
}
