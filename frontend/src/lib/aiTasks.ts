// Qué conexión de IA hace cada tarea. Mismas reglas que el servicio ai (services/ai/app/tasks.go):
// una tarea sin elegir usa la del asistente, y el asistente, la primera conexión.
import type { AiConnection, AiTask, AiTasks, Snapshot } from './types';

export const NO_TASKS: AiTasks = { assistant: '', flows: '', setup: '', replies: '' };

export const AI_TASKS: { id: AiTask; name: string; hint: string }[] = [
  { id: 'assistant', name: 'Assistant', hint: 'Chats with you in the side panel.' },
  { id: 'flows', name: 'Build flows', hint: 'Creates and changes flows.' },
  { id: 'setup', name: 'Connect APIs and bots', hint: 'Adds API connections and their endpoints, and sets up bots.' },
  { id: 'replies', name: 'Reply to customers', hint: 'Answers in new AI steps. Each step can use another one.' },
];

type Source = Pick<Snapshot, 'aiConnections' | 'aiTasks'>;

/** La conexión elegida para una tarea, si eligieron una. */
export const chosenFor = (data: Source, task: AiTask): AiConnection | undefined =>
  data.aiConnections.find((item) => item.id === data.aiTasks[task]);

export const connectionFor = (data: Source, task: AiTask): AiConnection | undefined =>
  chosenFor(data, task) ?? chosenFor(data, 'assistant') ?? data.aiConnections[0];

/** Cómo se nombra a la IA que hizo algo. */
export const aiLabel = (connection: AiConnection) => `${connection.name} (${connection.model})`;
