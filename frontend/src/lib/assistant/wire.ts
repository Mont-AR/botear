import type { AssistantMessage } from '../types';

/** La conversación hasta el último paso completo: un turno con herramientas sin todos sus resultados no se guarda. */
export function wholeRounds(wire: AssistantMessage[]): AssistantMessage[] {
  for (let i = wire.length - 1; i >= 0; i--) {
    const message = wire[i];
    if (message.role !== 'assistant') continue;
    const results = wire.length - 1 - i;
    return results < (message.toolCalls?.length ?? 0) ? wire.slice(0, i) : wire;
  }
  return wire;
}
