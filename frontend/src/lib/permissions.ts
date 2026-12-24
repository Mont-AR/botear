// Lo que puede hacer cada persona según su rol. Los servicios validan las mismas reglas.
import { OWNER_ROLE } from './types';
import type { Permission, Role, RoleAccess } from './types';

/** Solo los permisos de conversaciones se definen por cada bot. */
export const isConversationPermission = (permission: Permission) => permission.startsWith('conversations.');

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
