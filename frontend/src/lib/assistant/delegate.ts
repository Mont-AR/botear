// Reparto de tareas del asistente: si la persona eligió otra IA para armar flujos o para conectar
// APIs y bots, el asistente le pasa ese trabajo en vez de hacerlo.
import { chosenFor } from '../aiTasks';
import type { AiConnection, Snapshot } from '../types';
import { TOOLS, type ToolSpec } from './tools';

export type DelegatedTask = 'flows' | 'setup';

const TASK_TOOLS: Record<DelegatedTask, string[]> = {
  flows: ['create_flow', 'update_flow'],
  setup: ['connect_api', 'find_api_endpoints', 'add_api_endpoint', 'create_bot', 'update_bot'],
};
const WRITES = Object.values(TASK_TOOLS).flat();

const delegateTool = (name: string, what: string): ToolSpec => ({
  name,
  description: `Hands work to the AI that the person chose to ${what}. It can't see this chat: put in "instructions" everything it needs, such as facts, ids from get_overview and the language to write in. It does the work in Botear and answers with what it did.`,
  parameters: {
    type: 'object',
    properties: { instructions: { type: 'string', description: 'The whole request, with all the details.' } },
    required: ['instructions'],
    additionalProperties: false,
  },
});

const DELEGATES: Record<string, { task: DelegatedTask; tool: ToolSpec }> = {
  delegate_flows: { task: 'flows', tool: delegateTool('delegate_flows', 'create and change flows') },
  delegate_setup: { task: 'setup', tool: delegateTool('delegate_setup', 'connect APIs, find or add their endpoints, and create or change bots') },
};

export interface Plan {
  /** Las herramientas de la IA que conversa. */
  tools: ToolSpec[];
  /** Quién hace cada herramienta de reparto. */
  delegates: Record<string, { task: DelegatedTask; connection: AiConnection }>;
}

/** Qué hace la IA de la charla y qué le pasa a otra. */
export function planFor(data: Pick<Snapshot, 'aiConnections' | 'aiTasks'>, connectionId: string): Plan {
  const plan: Plan = { tools: [...TOOLS], delegates: {} };
  for (const [name, { task, tool }] of Object.entries(DELEGATES)) {
    const connection = chosenFor(data, task);
    if (!connection || connection.id === connectionId) continue;
    plan.tools = [...plan.tools.filter((item) => !TASK_TOOLS[task].includes(item.name)), tool];
    plan.delegates[name] = { task, connection };
  }
  return plan;
}

/** Las herramientas de quien recibe el trabajo: leer, probar y las de su tarea. */
export const toolsFor = (task: DelegatedTask): ToolSpec[] =>
  TOOLS.filter((item) => !WRITES.includes(item.name) || TASK_TOOLS[task].includes(item.name));

export const DELEGATE_NOTE = `

<your_part>
Another assistant is talking with the person and handed you one part of the work. You can't talk with the person: do the work with your tools and finish with a short summary of what you did, with the ids of what you created or changed. If something essential is missing, don't invent it: say what is missing.
</your_part>`;
