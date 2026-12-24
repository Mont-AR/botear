import { OWNER_ROLE, type Permission, type RoleAccess } from '../types';
import { mockDb, persist } from './backend';

/** Suma a la demo una segunda persona con el rol Agent y otra sin rol, para probar los permisos. */
export function addTeam(): void {
  const db = mockDb();
  db.users = db.users.filter((user) => user.role === OWNER_ROLE);
  db.users.push(
    { id: 'u-bruno', name: 'Bruno Sosa', email: 'bruno@laespiga.demo', role: 'agent' },
    { id: 'u-eli', name: 'Eli Rojas', email: 'eli@laespiga.demo', role: null },
  );
  db.roles = [
    {
      id: 'agent',
      name: 'Agent',
      description: '',
      permissions: ['flows.view', 'bots.view'],
      conversationDefault: ['conversations.view'],
      conversationOverrides: { 'b-sales': ['conversations.view', 'conversations.create', 'conversations.edit'] },
    },
  ];
  db.conversations.find((item) => item.id === 'c-julian')!.assignedTo = 'u-bruno';
  persist();
}

/** Cambia el rol Agent sin pasar por la administración de roles, que es de cada edición. */
export function setAccess(changes: Partial<RoleAccess>): void {
  Object.assign(mockDb().roles[0], changes);
  persist();
}

/** Deja al rol Agent solo con estos permisos, iguales en todos los bots. Cada acción incluye ver. */
export function grant(permissions: Permission[]): void {
  const all = [...new Set(permissions.flatMap((item) => [`${item.split('.')[0]}.view` as Permission, item]))];
  setAccess({
    permissions: all.filter((item) => !item.startsWith('conversations.')),
    conversationDefault: all.filter((item) => item.startsWith('conversations.')),
    conversationOverrides: {},
  });
}
