import { beforeEach, describe, expect, it } from 'vitest';
import { accessFrom, toggleAccess, togglePermission } from '../permissions';
import { ALL_PERMISSIONS, type Permission } from '../types';
import { ApiError, backend } from './backend';
import { DEMO_OPENAPI } from './seed';

const OWNER = 'u-ana';
const MEMBER = 'u-bruno';

const grant = (permissions: Permission[]) => backend.saveRoleAccess(OWNER, { agent: accessFrom(permissions) });
const code = (run: () => unknown) => {
  try {
    run();
  } catch (error) {
    return (error as ApiError).code;
  }
  return null;
};

beforeEach(() => backend.reset());

describe('permisos por rol', () => {
  beforeEach(() => grant([]));

  it('sin permiso de ver no recibe los datos', () => {
    const snapshot = backend.snapshot(MEMBER);
    expect(snapshot.flows).toEqual([]);
    expect(snapshot.flowOptions).toEqual([]);
    expect(snapshot.bots).toEqual([]);
    expect(snapshot.conversations).toEqual([]);
    expect(snapshot.messages).toEqual([]);
    expect(snapshot.examples).toHaveLength(3);
  });

  it('cada permiso de flujos habilita solo su acción', () => {
    const flow = { name: 'Nuevo nombre', definition: backend.snapshot(OWNER).flows[0].definition };

    grant(['flows.view']);
    expect(code(() => backend.createFlow(MEMBER, 'A'))).toBe('forbidden');
    expect(code(() => backend.saveFlow(MEMBER, 'f-cakes', flow))).toBe('forbidden');
    expect(code(() => backend.deleteFlow(MEMBER, 'f-cakes'))).toBe('forbidden');

    grant(['flows.create']);
    expect(code(() => backend.createFlow(MEMBER, 'A'))).toBeNull();
    expect(code(() => backend.saveFlow(MEMBER, 'f-cakes', flow))).toBe('forbidden');

    grant(['flows.edit']);
    expect(code(() => backend.saveFlow(MEMBER, 'f-cakes', flow))).toBeNull();
    expect(code(() => backend.deleteFlow(MEMBER, 'f-cakes'))).toBe('forbidden');

    grant(['flows.delete']);
    expect(code(() => backend.deleteFlow(MEMBER, 'f-cakes'))).toBeNull();
  });

  it('cada permiso de bots habilita solo su acción', () => {
    const input = { name: 'Nuevo', flowId: 'f-cakes', service: 'meta' as const };
    const changes = { name: 'Local', flowId: 'f-cakes' };

    grant(['bots.create']);
    expect(code(() => backend.createBot(MEMBER, input))).toBeNull();
    expect(code(() => backend.updateBot(MEMBER, 'b-espiga', changes))).toBe('forbidden');
    expect(code(() => backend.deleteBot(MEMBER, 'b-espiga'))).toBe('forbidden');

    grant(['bots.edit']);
    expect(code(() => backend.updateBot(MEMBER, 'b-espiga', changes))).toBeNull();
    expect(code(() => backend.createBot(MEMBER, input))).toBe('forbidden');

    grant(['bots.delete']);
    expect(code(() => backend.deleteBot(MEMBER, 'b-espiga'))).toBeNull();
    expect(backend.snapshot(OWNER).conversations.map((item) => item.botId)).not.toContain('b-espiga');
    expect(backend.snapshot(OWNER).bots.map((bot) => bot.id)).not.toContain('b-espiga');
  });

  it('en conversaciones, crear es responder y editar es asignar y tomar', () => {
    grant(['conversations.edit']);
    expect(code(() => backend.takeOverConversation(MEMBER, 'c-sofia'))).toBeNull();
    expect(code(() => backend.reply(MEMBER, 'c-sofia', 'Hola'))).toBe('forbidden');

    grant(['conversations.create']);
    expect(code(() => backend.reply(MEMBER, 'c-sofia', 'Hola'))).toBeNull();
    expect(code(() => backend.handBackConversation(MEMBER, 'c-sofia'))).toBe('forbidden');
    expect(code(() => backend.assignConversation(MEMBER, 'c-sofia', MEMBER))).toBe('forbidden');
    expect(code(() => backend.deleteConversation(MEMBER, 'c-sofia'))).toBe('forbidden');

    grant(['conversations.delete']);
    expect(code(() => backend.deleteConversation(MEMBER, 'c-sofia'))).toBeNull();
  });

  it('cualquier acción incluye ver', () => {
    grant(['flows.edit', 'bots.view']);
    const agent = backend.snapshot(OWNER).roles.find((role) => role.id === 'agent')!;
    expect(agent.permissions).toEqual(['flows.view', 'flows.edit', 'bots.view']);
    expect(agent.conversationDefault).toEqual([]);
  });

  it('solo el dueño pausa el bot, aun con todos los permisos', () => {
    grant([...ALL_PERMISSIONS]);
    expect(code(() => backend.setBotStatus(MEMBER, 'b-espiga', 'paused'))).toBe('forbidden');
    expect(code(() => backend.setBotStatus(OWNER, 'b-espiga', 'paused'))).toBeNull();
  });

  it('sin rol no tiene permisos, y el rol nuevo aplica enseguida', () => {
    backend.setMemberRole(OWNER, MEMBER, null);
    expect(backend.snapshot(MEMBER).flows).toEqual([]);
    backend.setMemberRole(OWNER, MEMBER, 'admin');
    expect(backend.snapshot(MEMBER).flows).not.toEqual([]);
  });

  it('un cambio en el rol alcanza a todos sus usuarios', () => {
    backend.setMemberRole(OWNER, 'u-carla', 'agent');
    grant(['flows.create']);
    expect(code(() => backend.createFlow(MEMBER, 'A'))).toBeNull();
    expect(code(() => backend.createFlow('u-carla', 'B'))).toBeNull();
  });

  it('solo el dueño cambia roles y permisos, y su rol es fijo', () => {
    expect(code(() => backend.saveRoleAccess(MEMBER, { agent: accessFrom([]) }))).toBe('forbidden');
    expect(code(() => backend.setMemberRole(MEMBER, 'u-carla', 'agent'))).toBe('forbidden');
    expect(code(() => backend.setMemberRole(OWNER, OWNER, 'agent'))).toBe('invalid');
    expect(code(() => backend.setMemberRole(OWNER, MEMBER, 'owner'))).toBe('invalid');
    expect(code(() => backend.saveRoleAccess(OWNER, { owner: accessFrom([]) }))).toBe('invalid');
  });
});

describe('roles propios', () => {
  const details = { name: 'Flow editor', description: 'Builds flows.' };
  const roleOf = (id: string) => backend.snapshot(OWNER).roles.find((role) => role.id === id)!;

  it('arranca con Admin y Agent, además del dueño', () => {
    expect(backend.snapshot(OWNER).roles.map((role) => role.name)).toEqual(['Admin', 'Agent']);
  });

  it('solo el dueño los crea, cambia y elimina', () => {
    expect(code(() => backend.createRole(MEMBER, details))).toBe('forbidden');
    const role = backend.createRole(OWNER, details);
    expect(code(() => backend.updateRole(MEMBER, role.id, details))).toBe('forbidden');
    expect(code(() => backend.deleteRole(MEMBER, role.id))).toBe('forbidden');
    expect(code(() => backend.saveRoleAccess(MEMBER, { [role.id]: accessFrom([]) }))).toBe('forbidden');
  });

  it('un rol nuevo no puede hacer nada hasta que le asignen permisos', () => {
    const role = backend.createRole(OWNER, details);
    backend.setMemberRole(OWNER, 'u-eli', role.id);
    expect(backend.snapshot('u-eli').flows).toEqual([]);
    expect(code(() => backend.createFlow('u-eli', 'A'))).toBe('forbidden');
    backend.saveRoleAccess(OWNER, { [role.id]: accessFrom(['flows.create']) });
    expect(code(() => backend.createFlow('u-eli', 'A'))).toBeNull();
    expect(roleOf(role.id).permissions).toEqual(['flows.view', 'flows.create']);
  });

  it('el nombre es obligatorio, único y no puede ser el del dueño', () => {
    expect(code(() => backend.createRole(OWNER, { ...details, name: ' ' }))).toBe('invalid');
    expect(code(() => backend.createRole(OWNER, { ...details, name: 'a'.repeat(41) }))).toBe('invalid');
    expect(code(() => backend.createRole(OWNER, { ...details, name: 'agent' }))).toBe('conflict');
    expect(code(() => backend.createRole(OWNER, { ...details, name: 'OWNER' }))).toBe('conflict');
    expect(code(() => backend.updateRole(OWNER, 'agent', { ...details, name: 'Agent' }))).toBeNull();
    expect(code(() => backend.updateRole(OWNER, 'agent', { ...details, name: 'Admin' }))).toBe('conflict');
  });

  it('no se elimina un rol con miembros', () => {
    expect(code(() => backend.deleteRole(OWNER, 'agent'))).toBe('conflict');
    backend.setMemberRole(OWNER, MEMBER, null);
    expect(code(() => backend.deleteRole(OWNER, 'agent'))).toBeNull();
    expect(backend.snapshot(OWNER).roles.map((role) => role.id)).toEqual(['admin']);
  });

  it('un miembro solo recibe un rol que existe', () => {
    expect(code(() => backend.setMemberRole(OWNER, MEMBER, 'inventado'))).toBe('invalid');
    expect(code(() => backend.addMember(OWNER, { name: 'N', email: 'n@example.com', role: 'inventado' }))).toBe('invalid');
    expect(code(() => backend.saveRoleAccess(OWNER, { inventado: accessFrom([]) }))).toBe('invalid');
  });
});

describe('conversaciones por cada bot', () => {
  // Bruno es Agent: responde, asigna y toma en Sales, y en los demás bots solo lee.
  const inFrontDesk = 'c-lucia';
  const inSales = 'c-sofia';
  const agentRole = () => backend.snapshot(OWNER).roles.find((role) => role.id === 'agent')!;
  const on = (botId: string, permissions: Permission[]) =>
    backend.saveRoleAccess(OWNER, { agent: { conversationOverrides: { ...agentRole().conversationOverrides, [botId]: permissions } } });

  it('responde en su bot y en otro no', () => {
    expect(code(() => backend.reply(MEMBER, inSales, 'Hola'))).toBeNull();
    expect(code(() => backend.reply(MEMBER, inFrontDesk, 'Hola'))).toBe('forbidden');
  });

  it('fuera de su bot solo lee: no asigna, ni toma, ni devuelve, ni elimina', () => {
    expect(conversationOf(inFrontDesk, MEMBER)).toBeTruthy();
    expect(code(() => backend.takeOverConversation(MEMBER, inFrontDesk))).toBe('forbidden');
    expect(code(() => backend.handBackConversation(MEMBER, inFrontDesk))).toBe('forbidden');
    expect(code(() => backend.assignConversation(MEMBER, inFrontDesk, OWNER))).toBe('forbidden');
    expect(code(() => backend.deleteConversation(MEMBER, inFrontDesk))).toBe('forbidden');
    expect(code(() => backend.takeOverConversation(MEMBER, inSales))).toBeNull();
  });

  it('los permisos de bots valen para todos los bots', () => {
    const changes = { name: 'Local', flowId: 'f-cakes' };
    expect(code(() => backend.updateBot(MEMBER, 'b-sales', changes))).toBe('forbidden');
    backend.saveRoleAccess(OWNER, { agent: { permissions: ['flows.view', 'bots.edit'] } });
    for (const botId of ['b-sales', 'b-espiga', 'b-support']) {
      expect(code(() => backend.updateBot(MEMBER, botId, changes)), botId).toBeNull();
    }
    expect(agentRole().permissions).toContain('bots.view');
    expect(backend.snapshot(MEMBER).bots).toHaveLength(3);
    expect(backend.snapshot(MEMBER).bots.every((bot) => bot.connection.webhookToken !== '')).toBe(true);
    expect(backend.snapshot(MEMBER).templates.length).toBeGreaterThan(0);
  });

  it('un permiso de bots no se guarda como permiso de un bot', () => {
    on('b-sales', ['bots.edit', 'conversations.view']);
    expect(agentRole().conversationOverrides['b-sales']).toEqual(['conversations.view']);
    expect(code(() => backend.updateBot(MEMBER, 'b-sales', { name: 'X', flowId: 'f-cakes' }))).toBe('forbidden');
  });

  it('sin ver las conversaciones de un bot no las recibe', () => {
    backend.saveRoleAccess(OWNER, { agent: { conversationDefault: [] } });
    const snapshot = backend.snapshot(MEMBER);
    expect(snapshot.conversations.every((item) => item.botId === 'b-sales')).toBe(true);
    const ids = snapshot.conversations.map((item) => item.id);
    expect(snapshot.messages.every((message) => ids.includes(message.conversationId))).toBe(true);
    expect(snapshot.messages.length).toBeGreaterThan(0);
  });

  it('sin ver bots, recibe solo el nombre de aquellos cuyas conversaciones ve', () => {
    backend.saveRoleAccess(OWNER, { agent: { permissions: [], conversationDefault: [] } });
    const { bots } = backend.snapshot(MEMBER);
    expect(bots.map((bot) => bot.id)).toEqual(['b-sales']);
    expect(bots[0].connection.values).toEqual({});
    expect(bots[0].connection.webhookToken).toBe('');
  });

  it('un bot sin permisos propios usa los de todos los bots, también si es nuevo', () => {
    const bot = backend.createBot(OWNER, { name: 'Nuevo', flowId: 'f-cakes', service: 'meta' });
    const contact = backend.simulateNewContact(bot.id);
    expect(code(() => backend.takeOverConversation(MEMBER, contact.id))).toBe('forbidden');
    backend.saveRoleAccess(OWNER, { agent: { conversationDefault: ['conversations.edit'] } });
    expect(code(() => backend.takeOverConversation(MEMBER, contact.id))).toBeNull();
    expect(agentRole().conversationDefault).toEqual(['conversations.view', 'conversations.edit']);
  });

  it('los permisos propios pueden ser menos que los de todos los bots', () => {
    backend.saveRoleAccess(OWNER, { agent: { conversationDefault: ['conversations.create'], conversationOverrides: { 'b-espiga': [] } } });
    expect(code(() => backend.reply(MEMBER, inSales, 'Hola'))).toBeNull();
    expect(code(() => backend.reply(MEMBER, inFrontDesk, 'Hola'))).toBe('forbidden');
    expect(conversationOf(inFrontDesk, MEMBER)).toBeUndefined();
  });

  it('solo se asigna a quien responde en ese bot', () => {
    expect(code(() => backend.assignConversation(OWNER, inFrontDesk, MEMBER))).toBe('invalid');
    expect(code(() => backend.assignConversation(OWNER, inSales, MEMBER))).toBeNull();
  });

  it('no acepta bots que no existen', () => {
    expect(code(() => on('b-nada', []))).toBe('invalid');
  });

  it('si el asesor pierde el permiso en ese bot, sus conversaciones vuelven a esperar', () => {
    on('b-sales', ['conversations.view']);
    expect(conversationOf('c-julian')).toMatchObject({ handledBy: 'waiting', assignedTo: null });
  });

  it('si cambia de rol, también', () => {
    backend.setMemberRole(OWNER, MEMBER, null);
    expect(conversationOf('c-julian')).toMatchObject({ handledBy: 'waiting', assignedTo: null });
  });

  it('una conversación con el bot no pasa a esperar al perder al asignado', () => {
    backend.assignConversation(OWNER, inSales, MEMBER);
    backend.setMemberRole(OWNER, MEMBER, null);
    expect(conversationOf(inSales)).toMatchObject({ handledBy: 'bot', assignedTo: null });
  });

  it('eliminar un bot borra sus permisos propios', () => {
    backend.deleteBot(OWNER, 'b-sales');
    expect(agentRole().conversationOverrides).toEqual({});
  });

  it('el dueño actúa en todos los bots', () => {
    expect(code(() => backend.reply(OWNER, inFrontDesk, 'Hola'))).toBeNull();
    expect(code(() => backend.deleteBot(OWNER, 'b-sales'))).toBeNull();
  });

  it('solo el dueño cambia los permisos por bot', () => {
    expect(code(() => backend.saveRoleAccess(MEMBER, { agent: { conversationOverrides: {} } }))).toBe('forbidden');
  });
});

describe('toggleAccess', () => {
  const access = { permissions: [] as Permission[], conversationDefault: ['conversations.view'] as Permission[], conversationOverrides: {} };

  it('en un bot crea sus permisos a partir de los de todos los bots', () => {
    const next = toggleAccess(access, 'b1', 'conversations.create', true);
    expect(next.conversationOverrides).toEqual({ b1: ['conversations.view', 'conversations.create'] });
    expect(next.conversationDefault).toEqual(['conversations.view']);
  });

  it('los permisos de bots no dependen del bot elegido', () => {
    const next = toggleAccess(access, 'b1', 'bots.edit', true);
    expect(next.permissions).toEqual(['bots.view', 'bots.edit']);
    expect(next.conversationOverrides).toEqual({});
  });
});

describe('equipo', () => {
  const input = { name: 'Nueva', email: 'Nueva@Example.com', role: 'agent' };

  it('el dueño suma miembros con un rol', () => {
    expect(code(() => backend.addMember(MEMBER, input))).toBe('forbidden');
    backend.addMember(OWNER, input);
    const added = backend.snapshot(OWNER).members.find((user) => user.email === 'nueva@example.com');
    expect(added?.role).toBe('agent');
  });

  it('valida el correo y que no se repita', () => {
    expect(code(() => backend.addMember(OWNER, { ...input, email: 'nada' }))).toBe('invalid');
    expect(code(() => backend.addMember(OWNER, { ...input, email: 'ana@laespiga.demo' }))).toBe('conflict');
    expect(code(() => backend.addMember(OWNER, { ...input, role: 'owner' }))).toBe('invalid');
  });

  it('no se puede quitar al dueño', () => {
    expect(code(() => backend.removeMember(OWNER, OWNER))).toBe('invalid');
    backend.removeMember(OWNER, MEMBER);
    expect(backend.snapshot(OWNER).members.map((user) => user.id)).not.toContain(MEMBER);
  });
});

describe('conexión del bot', () => {
  const complete = {
    values: { phoneNumberId: '123', wabaId: '456' },
    secrets: { accessToken: 'token-secreto', appSecret: 'app-secreto' },
  };
  const bot = () => backend.snapshot(OWNER).bots.find((item) => item.id === 'b-support')!;

  it('un bot nuevo arranca sin conectar y con su servicio', () => {
    const created = backend.createBot(OWNER, { name: 'Nuevo', flowId: 'f-cakes', service: 'meta' });
    expect(created.service).toBe('meta');
    expect(created.connection.status).toBe('not_configured');
  });

  it('un bot no puede usar un flujo de ejemplo', () => {
    const input = { name: 'Nuevo', flowId: 'ex-salon', service: 'meta' as const };
    expect(code(() => backend.createBot(OWNER, input))).toBe('invalid');
  });

  it('con los datos obligatorios queda sin probar, y se puede probar', () => {
    expect(code(() => backend.testBotConnection(OWNER, 'b-support'))).toBe('invalid');
    backend.saveBotConnection(OWNER, 'b-support', complete);
    expect(bot().connection.status).toBe('untested');
    backend.testBotConnection(OWNER, 'b-support');
    expect(bot().connection.status).toBe('connected');
  });

  it('guardar cambios vuelve a pedir la prueba', () => {
    backend.saveBotConnection(OWNER, 'b-support', complete);
    backend.testBotConnection(OWNER, 'b-support');
    backend.saveBotConnection(OWNER, 'b-support', { values: { ...complete.values, wabaId: '789' }, secrets: {} });
    expect(bot().connection.status).toBe('untested');
  });

  it('nunca devuelve el valor de un secreto, y uno vacío conserva el anterior', () => {
    backend.saveBotConnection(OWNER, 'b-support', complete);
    backend.saveBotConnection(OWNER, 'b-support', { values: complete.values, secrets: { accessToken: '' } });
    expect(bot().connection.secretsSet).toEqual(['accessToken', 'appSecret']);
    expect(JSON.stringify(backend.snapshot(OWNER))).not.toContain('secreto');
  });

  it('el token del webhook lo genera Botear y no se puede cambiar', () => {
    const created = backend.createBot(OWNER, { name: 'Nuevo', flowId: 'f-cakes', service: 'meta' });
    const other = backend.createBot(OWNER, { name: 'Otro', flowId: 'f-cakes', service: 'meta' });
    expect(created.connection.webhookToken).toMatch(/^[0-9a-f]{48}$/);
    expect(other.connection.webhookToken).not.toBe(created.connection.webhookToken);
    backend.saveBotConnection(OWNER, created.id, { values: { ...complete.values, webhookToken: 'mio' }, secrets: complete.secrets });
    const saved = backend.snapshot(OWNER).bots.find((item) => item.id === created.id)!;
    expect(saved.connection.webhookToken).toBe(created.connection.webhookToken);
    expect(saved.connection.values).toEqual(complete.values);
  });

  it('el teléfono se lee del servicio al probar, y otro número lo borra', () => {
    backend.saveBotConnection(OWNER, 'b-support', complete);
    expect(bot().connection.address).toBeNull();
    backend.testBotConnection(OWNER, 'b-support');
    expect(bot().connection.address).toBeTruthy();
    backend.saveBotConnection(OWNER, 'b-support', { values: { ...complete.values, wabaId: '789' }, secrets: {} });
    expect(bot().connection.address).toBeTruthy();
    backend.saveBotConnection(OWNER, 'b-support', { values: { ...complete.values, phoneNumberId: '999' }, secrets: {} });
    expect(bot().connection.address).toBeNull();
  });

  it('valida el formato de los campos', () => {
    const values = { ...complete.values, phoneNumberId: 'abc' };
    expect(code(() => backend.saveBotConnection(OWNER, 'b-support', { values, secrets: {} }))).toBe('invalid');
  });

  it('editar la conexión requiere bots.edit', () => {
    grant(['bots.view']);
    expect(code(() => backend.saveBotConnection(MEMBER, 'b-support', complete))).toBe('forbidden');
    expect(code(() => backend.testBotConnection(MEMBER, 'b-espiga'))).toBe('forbidden');
  });

  it('quien solo ve conversaciones no recibe los datos de conexión', () => {
    grant(['conversations.view']);
    const connection = backend.snapshot(MEMBER).bots[0].connection;
    expect(connection.values).toEqual({});
    expect(connection.secretsSet).toEqual([]);
    expect(connection.webhookToken).toBe('');
  });
});

describe('organización', () => {
  it('solo el dueño cambia su configuración', () => {
    const changes = { name: 'Otro nombre', timeZone: 'UTC' };
    expect(code(() => backend.updateOrganization(MEMBER, changes))).toBe('forbidden');
    expect(code(() => backend.updateOrganization(OWNER, { ...changes, name: ' ' }))).toBe('invalid');
    backend.updateOrganization(OWNER, changes);
    expect(backend.snapshot(MEMBER).organization).toEqual(changes);
  });
});

describe('togglePermission', () => {
  it('marcar una acción suma ver', () => {
    expect(togglePermission([], 'bots.edit', true)).toEqual(['bots.view', 'bots.edit']);
  });

  it('quitar ver quita las acciones de ese recurso y nada más', () => {
    expect(togglePermission(['flows.view', 'bots.view', 'bots.edit'], 'bots.view', false)).toEqual(['flows.view']);
  });

  it('quitar una acción conserva ver', () => {
    expect(togglePermission(['bots.view', 'bots.edit'], 'bots.edit', false)).toEqual(['bots.view']);
  });
});

const conversationOf = (id: string, user = OWNER) => backend.snapshot(user).conversations.find((item) => item.id === id)!;

describe('quién atiende y asignación', () => {
  it('responder toma la conversación y la asigna si no tenía asesor', () => {
    backend.reply(MEMBER, 'c-sofia', 'Hola');
    expect(conversationOf('c-sofia')).toMatchObject({ handledBy: 'agent', assignedTo: MEMBER });
  });

  it('responder no le quita la conversación al asesor asignado', () => {
    backend.reply(OWNER, 'c-julian', 'Hola');
    expect(conversationOf('c-julian').assignedTo).toBe(MEMBER);
  });

  it('un mensaje rechazado por la ventana no toma la conversación', () => {
    backend.handBackConversation(OWNER, 'c-ramiro');
    const message = backend.reply(OWNER, 'c-ramiro', 'Hola');
    expect(message.status).toBe('failed');
    expect(conversationOf('c-ramiro').handledBy).toBe('bot');
  });

  it('asignar no cambia quién atiende', () => {
    backend.assignConversation(OWNER, 'c-sofia', MEMBER);
    expect(conversationOf('c-sofia')).toMatchObject({ handledBy: 'bot', assignedTo: MEMBER });
    backend.assignConversation(OWNER, 'c-sofia', null);
    expect(conversationOf('c-sofia').assignedTo).toBeNull();
  });

  it('solo se asigna a quien puede responder', () => {
    expect(code(() => backend.assignConversation(OWNER, 'c-sofia', 'u-eli'))).toBe('invalid');
  });

  it('el flujo que deriva deja la conversación esperando y el bot deja de responder', () => {
    backend.simulateInbound('c-sofia', 'hola');
    backend.simulateInbound('c-sofia', '3');
    expect(conversationOf('c-sofia').handledBy).toBe('waiting');
    const before = backend.snapshot(OWNER).messages.length;
    backend.simulateInbound('c-sofia', 'sigo acá');
    expect(backend.snapshot(OWNER).messages.length).toBe(before + 1);
  });

  it('al devolverla, el bot vuelve a responder conservando la asignación', () => {
    backend.handBackConversation(OWNER, 'c-julian');
    expect(conversationOf('c-julian')).toMatchObject({ handledBy: 'bot', assignedTo: MEMBER });
    const before = backend.snapshot(OWNER).messages.length;
    backend.simulateInbound('c-julian', 'hola');
    expect(backend.snapshot(OWNER).messages.length).toBe(before + 2);
  });

  it('eliminar un miembro libera sus conversaciones', () => {
    backend.removeMember(OWNER, MEMBER);
    expect(conversationOf('c-julian')).toMatchObject({ handledBy: 'waiting', assignedTo: null });
  });
});

describe('conexiones a la IA', () => {
  const input = { name: 'Asistente', provider: 'anthropic' as const, model: 'claude-opus-5-5', baseUrl: '', secret: 'sk-ant-secreta' };

  it('solo el dueño las administra y la clave nunca se devuelve', () => {
    expect(code(() => backend.saveAiConnection(MEMBER, null, input))).toBe('forbidden');
    const saved = backend.saveAiConnection(OWNER, null, input);
    expect(saved).toMatchObject({ baseUrl: 'https://api.anthropic.com', secretSet: true });
    expect(JSON.stringify(backend.snapshot(OWNER).aiConnections)).not.toContain('sk-ant');
    expect(backend.snapshot('u-eli').aiConnections).toEqual([]);
  });

  it('pide modelo, clave y, para LM Studio, la URL', () => {
    expect(code(() => backend.saveAiConnection(OWNER, null, { ...input, model: '' }))).toBe('invalid');
    expect(code(() => backend.saveAiConnection(OWNER, null, { ...input, model: 'claude opus' }))).toBe('invalid');
    expect(code(() => backend.saveAiConnection(OWNER, null, { ...input, secret: '' }))).toBe('invalid');
    const local = { ...input, provider: 'lmstudio' as const, model: 'qwen3-4b', secret: '' };
    expect(code(() => backend.saveAiConnection(OWNER, null, local))).toBe('invalid');
    const saved = backend.saveAiConnection(OWNER, null, { ...local, baseUrl: 'http://host.docker.internal:1234/v1' });
    expect(saved.secretSet).toBe(false);
    expect(code(() => backend.saveAiConnection(OWNER, null, { ...local, baseUrl: 'http://lm.example.com/v1' }))).toBe('invalid');
  });

  it('cambiar de URL pide de nuevo la clave', () => {
    const saved = backend.saveAiConnection(OWNER, null, input);
    const moved = { ...input, baseUrl: 'https://proxy.example.com', secret: '' };
    expect(code(() => backend.saveAiConnection(OWNER, saved.id, moved))).toBe('invalid');
    expect(code(() => backend.saveAiConnection(OWNER, saved.id, { ...input, name: 'Otro', secret: '' }))).toBeNull();
  });

  it('no se elimina si un flujo propio la usa', () => {
    const saved = backend.saveAiConnection(OWNER, null, input);
    const flow = backend.createFlow(OWNER, 'Con IA');
    const definition = {
      start: 'ia',
      nodes: {
        ia: { kind: 'ai' as const, connectionId: saved.id, message: 'Hola', instructions: '', knowledge: '', options: [], onError: 'fin', position: { x: 0, y: 0 } },
        fin: { message: 'Chau', options: [], position: { x: 0, y: 0 } },
      },
    };
    backend.saveFlow(OWNER, flow.id, { name: flow.name, definition });
    expect(code(() => backend.deleteAiConnection(OWNER, saved.id))).toBe('conflict');
    backend.deleteFlow(OWNER, flow.id);
    expect(code(() => backend.deleteAiConnection(OWNER, saved.id))).toBeNull();
  });

  it('la demo no llama al proveedor', () => {
    const saved = backend.saveAiConnection(OWNER, null, input);
    expect(code(() => backend.testAiConnection(OWNER, saved.id))).toBe('invalid');
    const messages = [{ role: 'user' as const, content: 'Una pizzería' }];
    expect(code(() => backend.flowAssistant(OWNER, saved.id, messages, null))).toBe('invalid');
    expect(code(() => backend.flowAssistant(MEMBER, saved.id, messages, null))).toBe('forbidden');
    expect(code(() => backend.deleteAiConnection(OWNER, saved.id))).toBeNull();
  });
});

describe('conexiones a APIs', () => {
  const input = { name: 'CRM', baseUrl: 'https://crm.example.com/', authHeader: 'X-Key', secret: 'abc' };

  it('solo el dueño las administra y el secreto nunca se devuelve', () => {
    expect(code(() => backend.saveApiConnection(MEMBER, null, input))).toBe('forbidden');
    const saved = backend.saveApiConnection(OWNER, null, input);
    expect(saved.baseUrl).toBe('https://crm.example.com');
    expect(JSON.stringify(backend.snapshot(OWNER).apiConnections)).not.toContain('abc');
  });

  it('exige https salvo en la máquina local, y sin claves en la URL', () => {
    expect(code(() => backend.saveApiConnection(OWNER, null, { ...input, baseUrl: 'http://crm.example.com' }))).toBe('invalid');
    expect(code(() => backend.saveApiConnection(OWNER, null, { ...input, baseUrl: 'http://localhost:3000' }))).toBeNull();
    expect(code(() => backend.saveApiConnection(OWNER, null, { ...input, baseUrl: 'https://crm.example.com?key=abc' }))).toBe('invalid');
    expect(code(() => backend.saveApiConnection(OWNER, null, { ...input, baseUrl: 'https://u:p@crm.example.com' }))).toBe('invalid');
  });

  it('cambiar de servidor pide de nuevo el secreto', () => {
    const saved = backend.saveApiConnection(OWNER, null, input);
    const moved = { ...input, baseUrl: 'https://otro.example.com', secret: '' };
    expect(code(() => backend.saveApiConnection(OWNER, saved.id, moved))).toBe('invalid');
    expect(code(() => backend.saveApiConnection(OWNER, saved.id, { ...moved, secret: 'nuevo' }))).toBeNull();
  });

  it('no se elimina si un flujo propio la usa', () => {
    const copy = backend.duplicateFlow(OWNER, 'ex-property');
    expect(code(() => backend.deleteApiConnection(OWNER, 'api-catalog'))).toBe('conflict');
    backend.deleteFlow(OWNER, copy.id);
    expect(code(() => backend.deleteApiConnection(OWNER, 'api-catalog'))).toBeNull();
  });

  it('sin permiso de ver flujos no recibe las conexiones', () => {
    expect(backend.snapshot('u-eli').apiConnections).toEqual([]);
  });

  describe('endpoints', () => {
    const endpoints = () => backend.snapshot(OWNER).apiConnections[0].endpoints;
    const pathsOf = () => endpoints().map((item) => `${item.method} ${item.path}`);
    const manual = { method: 'GET' as const, path: '/agents', description: '', responseExample: '' };

    it('quien ve flujos los ve, con su origen y lo que devuelven', () => {
      const endpoint = backend.snapshot(MEMBER).apiConnections[0].endpoints[0];
      expect(endpoint).toMatchObject({ method: 'GET', path: '/properties', source: 'detected' });
      expect(endpoint.response?.type).toBe('object');
    });

    it('solo el dueño los cambia', () => {
      expect(code(() => backend.saveApiEndpoint(MEMBER, 'api-catalog', null, manual))).toBe('forbidden');
      expect(code(() => backend.deleteApiEndpoint(MEMBER, 'api-catalog', 'ep-zones'))).toBe('forbidden');
      expect(code(() => backend.detectApiEndpoints(MEMBER, 'api-catalog', DEMO_OPENAPI))).toBe('forbidden');
    });

    it('de un ejemplo guarda los tipos y nunca los valores', () => {
      backend.saveApiEndpoint(OWNER, 'api-catalog', null, { ...manual, responseExample: '{"email":"secreto@example.com","age":30}' });
      const added = endpoints().find((item) => item.path === '/agents')!;
      expect(added.source).toBe('manual');
      expect(added.response).toEqual({
        type: 'object',
        fields: [
          { name: 'email', schema: { type: 'string' } },
          { name: 'age', schema: { type: 'number' } },
        ],
      });
      expect(JSON.stringify(backend.snapshot(OWNER).apiConnections)).not.toContain('secreto');
    });

    it('sin ejemplo queda sin especificar, y un ejemplo inválido se rechaza', () => {
      backend.saveApiEndpoint(OWNER, 'api-catalog', null, manual);
      expect(endpoints().find((item) => item.path === '/agents')?.response).toBeNull();
      expect(code(() => backend.saveApiEndpoint(OWNER, 'api-catalog', null, { ...manual, path: '/x', responseExample: '{nope' }))).toBe('invalid');
    });

    it('la ruta queda dentro de la conexión', () => {
      for (const path of ['agents', '//evil.com/x', 'https://evil.com', '/a/../b', '/a b', '/a#b', '/a\\b']) {
        expect(code(() => backend.saveApiEndpoint(OWNER, 'api-catalog', null, { ...manual, path })), path).toBe('invalid');
      }
    });

    it('no se repite el mismo método y ruta', () => {
      expect(code(() => backend.saveApiEndpoint(OWNER, 'api-catalog', null, { ...manual, path: '/properties' }))).toBe('conflict');
      expect(code(() => backend.saveApiEndpoint(OWNER, 'api-catalog', null, { ...manual, method: 'POST', path: '/properties' }))).toBeNull();
    });

    it('detectar reemplaza lo detectado y conserva lo cargado a mano', () => {
      const result = backend.detectApiEndpoints(OWNER, 'api-catalog', DEMO_OPENAPI);
      expect(result).toEqual({ detected: 2, skipped: 1 });
      expect(pathsOf().sort()).toEqual(['GET /properties', 'GET /zones', 'POST /contacts']);
      expect(endpoints().find((item) => item.path === '/zones')?.source).toBe('manual');
    });

    it('editar uno detectado lo vuelve propio y detectar ya no lo pisa', () => {
      backend.saveApiEndpoint(OWNER, 'api-catalog', 'ep-search', { method: 'GET', path: '/properties', description: 'Mía', responseExample: '[]' });
      backend.detectApiEndpoints(OWNER, 'api-catalog', DEMO_OPENAPI);
      const own = endpoints().filter((item) => item.path === '/properties');
      expect(own).toHaveLength(1);
      expect(own[0]).toMatchObject({ description: 'Mía', source: 'manual' });
    });

    it('un documento inválido no borra nada', () => {
      const before = pathsOf();
      expect(code(() => backend.detectApiEndpoints(OWNER, 'api-catalog', 'nope'))).toBe('invalid');
      expect(code(() => backend.detectApiEndpoints(OWNER, 'api-catalog', '{"a":1}'))).toBe('invalid');
      expect(pathsOf()).toEqual(before);
    });

    it('una conexión nueva arranca sin endpoints y los conserva al editarla', () => {
      const saved = backend.saveApiConnection(OWNER, null, input);
      expect(saved.endpoints).toEqual([]);
      backend.saveApiEndpoint(OWNER, saved.id, null, manual);
      backend.saveApiConnection(OWNER, saved.id, { ...input, name: 'Otro', secret: '' });
      expect(backend.snapshot(OWNER).apiConnections.find((item) => item.id === saved.id)?.endpoints).toHaveLength(1);
    });
  });
});

describe('templates', () => {
  const input = {
    name: 'new_order',
    language: 'en_US',
    category: 'utility' as const,
    header: '',
    body: 'Hi {{1}}, thanks for your order.',
    footer: '',
    samples: { '1': 'Marta' },
    buttons: [],
  };

  it('editar requiere bots.edit y ver requiere bots.view', () => {
    grant(['bots.view']);
    expect(backend.snapshot(MEMBER).templates.length).toBe(3);
    expect(code(() => backend.createTemplate(MEMBER, 'b-espiga', input))).toBe('forbidden');
    grant([]);
    expect(backend.snapshot(MEMBER).templates).toEqual([]);
  });

  it('un template nuevo queda en revisión, en la cuenta del bot', () => {
    expect(backend.createTemplate(OWNER, 'b-espiga', input)).toMatchObject({ status: 'pending', accountId: '200000000000001' });
  });

  it('sin cuenta conectada no se puede crear', () => {
    expect(code(() => backend.createTemplate(OWNER, 'b-support', input))).toBe('invalid');
  });

  it('nombre y contenido siguen las reglas de Meta', () => {
    expect(code(() => backend.createTemplate(OWNER, 'b-espiga', { ...input, name: 'New Order' }))).toBe('invalid');
    expect(code(() => backend.createTemplate(OWNER, 'b-espiga', { ...input, samples: {} }))).toBe('invalid');
    expect(code(() => backend.createTemplate(OWNER, 'b-espiga', { ...input, body: '{{1}} is ready', samples: { '1': 'x' } }))).toBe('invalid');
    expect(code(() => backend.createTemplate(OWNER, 'b-espiga', { ...input, body: 'Hi {{2}}, thanks.', samples: { '2': 'x' } }))).toBe('invalid');
  });

  it('el nombre es único por idioma dentro de la cuenta', () => {
    backend.createTemplate(OWNER, 'b-espiga', input);
    expect(code(() => backend.createTemplate(OWNER, 'b-espiga', input))).toBe('conflict');
    expect(code(() => backend.createTemplate(OWNER, 'b-espiga', { ...input, language: 'es_AR' }))).toBeNull();
  });

  it('no se edita en revisión, y editar lo devuelve a revisión', () => {
    const { category, header, body, footer, samples, buttons } = input;
    const content = { category, header, body, footer, samples, buttons };
    expect(code(() => backend.updateTemplate(OWNER, 't-weekend', content))).toBe('conflict');
    backend.updateTemplate(OWNER, 't-order-ready', content);
    expect(backend.snapshot(OWNER).templates.find((item) => item.id === 't-order-ready')?.status).toBe('pending');
  });

  it('un aprobado no cambia de categoría', () => {
    const { header, body, footer, samples, buttons } = input;
    expect(code(() => backend.updateTemplate(OWNER, 't-order-ready', { category: 'marketing', header, body, footer, samples, buttons }))).toBe('invalid');
  });
});
