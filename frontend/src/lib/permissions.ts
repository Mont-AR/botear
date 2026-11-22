// Roles, permisos y sus textos. El backend real valida las mismas reglas.
import { ALL_PERMISSIONS, OWNER_ROLE } from './types';
import type { Permission, Resource, Role, RoleAccess } from './types';

export const OWNER_INFO = { label: 'Owner', description: 'Has every permission on every bot, manages the team, and pauses whole bots.' };

export const MAX_ROLE_NAME = 40;

export const PERMISSION_GROUPS: {
  label: string;
  permissions: { id: Permission; label: string; description: string }[];
}[] = [
  {
    label: 'Flows',
    permissions: [
      { id: 'flows.view', label: 'View flows', description: 'List, open, and test flows.' },
      { id: 'flows.create', label: 'Create flows', description: 'Create new flows and duplicate existing ones.' },
      { id: 'flows.edit', label: 'Edit flows', description: 'Change messages, options, and connections.' },
      { id: 'flows.delete', label: 'Delete flows', description: 'Delete flows that no bot is using.' },
    ],
  },
  {
    label: 'Bots',
    permissions: [
      { id: 'bots.view', label: 'View bots', description: 'See bots, their flow, and their connection details. Secrets are never shown.' },
      { id: 'bots.create', label: 'Create bots', description: 'Connect a new bot to a flow.' },
      { id: 'bots.edit', label: 'Edit bots', description: "Change a bot's name, flow, connection, and message templates." },
      { id: 'bots.delete', label: 'Delete bots', description: 'Delete a bot and all its conversations.' },
    ],
  },
  {
    label: 'Conversations',
    permissions: [
      { id: 'conversations.view', label: 'View conversations', description: 'See conversations and their history.' },
      { id: 'conversations.create', label: 'Reply', description: 'Send messages. Replying takes the conversation over from the bot.' },
      { id: 'conversations.edit', label: 'Assign and hand over', description: 'Assign agents, take over a conversation, or hand it back to the bot.' },
      { id: 'conversations.delete', label: 'Delete conversations', description: 'Delete a conversation and its history.' },
    ],
  },
];

/** Solo los permisos de conversaciones se definen por cada bot. */
export const isConversationPermission = (permission: Permission) => permission.startsWith('conversations.');

/** Reparte una lista de permisos: lo de conversaciones queda para todos los bots. */
export function accessFrom(permissions: Permission[]): RoleAccess {
  return normalizeAccess({ permissions, conversationDefault: permissions, conversationOverrides: {} });
}

/** Los roles con los que arranca una instalación. El dueño puede cambiarlos y crear otros. */
export function defaultRoles(): Role[] {
  return [
    {
      id: 'admin',
      name: 'Admin',
      description: 'Runs flows, bots, and conversations day to day.',
      ...accessFrom([...ALL_PERMISSIONS]),
    },
    {
      id: 'agent',
      name: 'Agent',
      description: 'Answers contacts and takes over conversations.',
      ...accessFrom(['flows.view', 'bots.view', 'conversations.view', 'conversations.create', 'conversations.edit']),
    },
  ];
}

export function roleLabel(roles: Role[], roleId: string | null): string {
  if (roleId === OWNER_ROLE) return OWNER_INFO.label;
  return roles.find((role) => role.id === roleId)?.name ?? 'No role';
}

/** Lo que el rol puede hacer con las conversaciones de ese bot. `null` es lo que vale para los bots sin permisos propios. */
export function conversationPermissions(access: RoleAccess, botId: string | null): Permission[] {
  return botId && Object.hasOwn(access.conversationOverrides, botId) ? access.conversationOverrides[botId] : access.conversationDefault;
}

/** Si el rol lo tiene. En conversaciones, si lo tiene en algún bot: para actuar se usa `roleCanOnBot`. */
export function roleHas(roles: Role[], roleId: string | null, permission: Permission): boolean {
  if (roleId === OWNER_ROLE) return true;
  const role = roles.find((item) => item.id === roleId);
  if (!role) return false;
  if (!isConversationPermission(permission)) return role.permissions.includes(permission);
  return role.conversationDefault.includes(permission) || Object.values(role.conversationOverrides).some((list) => list.includes(permission));
}

export function roleCanOnBot(roles: Role[], roleId: string | null, permission: Permission, botId: string): boolean {
  if (roleId === OWNER_ROLE) return true;
  const role = roles.find((item) => item.id === roleId);
  return !!role && conversationPermissions(role, botId).includes(permission);
}

const conversationList = (permissions: Permission[]) => normalizePermissions(permissions).filter(isConversationPermission);

/** Cada lista queda con lo suyo y cada acción incluye ver. */
export function normalizeAccess(access: RoleAccess): RoleAccess {
  return {
    permissions: normalizePermissions(access.permissions).filter((item) => !isConversationPermission(item)),
    conversationDefault: conversationList(access.conversationDefault),
    conversationOverrides: Object.fromEntries(
      Object.entries(access.conversationOverrides).map(([botId, list]) => [botId, conversationList(list)]),
    ),
  };
}

/** Marca o desmarca un permiso en el lugar que le corresponde. `botId` es el bot elegido para conversaciones. */
export function toggleAccess(access: RoleAccess, botId: string | null, permission: Permission, enabled: boolean): RoleAccess {
  if (!isConversationPermission(permission)) {
    return normalizeAccess({ ...access, permissions: togglePermission(access.permissions, permission, enabled) });
  }
  const next = togglePermission(conversationPermissions(access, botId), permission, enabled);
  if (botId) return normalizeAccess({ ...access, conversationOverrides: { ...access.conversationOverrides, [botId]: next } });
  return normalizeAccess({ ...access, conversationDefault: next });
}

export function sameAccess(a: RoleAccess, b: RoleAccess): boolean {
  const keys = Object.keys(a.conversationOverrides);
  return (
    sameGrants(a.permissions, b.permissions) &&
    sameGrants(a.conversationDefault, b.conversationDefault) &&
    keys.length === Object.keys(b.conversationOverrides).length &&
    keys.every((key) => Object.hasOwn(b.conversationOverrides, key) && sameGrants(a.conversationOverrides[key], b.conversationOverrides[key]))
  );
}

const resourceOf = (permission: Permission) => permission.split('.')[0] as Resource;

/** Cualquier acción sobre un recurso implica poder verlo. Devuelve siempre el mismo orden. */
export function normalizePermissions(permissions: Permission[]): Permission[] {
  const result = new Set(permissions);
  for (const permission of permissions) result.add(`${resourceOf(permission)}.view`);
  return ALL_PERMISSIONS.filter((item) => result.has(item));
}

/** Marcar una acción suma "ver"; quitar "ver" quita todas las acciones del recurso. */
export function togglePermission(current: Permission[], permission: Permission, enabled: boolean): Permission[] {
  if (enabled) return normalizePermissions([...current, permission]);
  if (permission.endsWith('.view')) {
    return current.filter((item) => resourceOf(item) !== resourceOf(permission));
  }
  return current.filter((item) => item !== permission);
}

export const sameGrants = (a: Permission[], b: Permission[]) =>
  a.length === b.length && a.every((item) => b.includes(item));

