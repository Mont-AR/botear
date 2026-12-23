package svc

import (
	"slices"
	"strings"
)

// Permisos de los roles. Los de conversaciones se definen por bot.
var AllPermissions = []string{
	"flows.view", "flows.create", "flows.edit", "flows.delete",
	"bots.view", "bots.create", "bots.edit", "bots.delete",
	"conversations.view", "conversations.create", "conversations.edit", "conversations.delete",
}

// Access son los permisos de un rol: los generales, los de conversaciones para todos los bots
// y los de conversaciones de cada bot que tenga los suyos.
type Access struct {
	Permissions           []string            `json:"permissions"`
	ConversationDefault   []string            `json:"conversationDefault"`
	ConversationOverrides map[string][]string `json:"conversationOverrides"`
}

// IsConversationPermission indica si el permiso es de conversaciones.
func IsConversationPermission(permission string) bool {
	return strings.HasPrefix(permission, "conversations.")
}

func contains(list []string, item string) bool { return slices.Contains(list, item) }

// NormalizePermissions deja solo permisos conocidos, suma "ver" a cada acción y los ordena.
// Con conversations elige los de conversaciones; si no, los otros.
func NormalizePermissions(list []string, conversations bool) []string {
	has := map[string]bool{}
	for _, p := range list {
		if !contains(AllPermissions, p) || IsConversationPermission(p) != conversations {
			continue
		}
		has[p] = true
		resource, _, _ := strings.Cut(p, ".")
		has[resource+".view"] = true
	}
	out := []string{}
	for _, p := range AllPermissions {
		if has[p] {
			out = append(out, p)
		}
	}
	return out
}

// Normalize deja cada lista con lo suyo y cada acción con su "ver".
func (a Access) Normalize() Access {
	out := Access{
		Permissions:           NormalizePermissions(a.Permissions, false),
		ConversationDefault:   NormalizePermissions(a.ConversationDefault, true),
		ConversationOverrides: map[string][]string{},
	}
	for bot, list := range a.ConversationOverrides {
		out.ConversationOverrides[bot] = NormalizePermissions(list, true)
	}
	return out
}

// ReplyAccess dice, para soltar asignaciones, quién puede responder en qué bots. Cada rol va una
// sola vez, con sus bots como los da BotsWith, así el pedido no crece con los miembros.
type ReplyAccess struct {
	Members map[string]string    `json:"members"` // usuario → rol ("owner", id de rol, o "" sin rol)
	Roles   map[string]ReplyBots `json:"roles"`
}

// ReplyBots: si ByDefault, puede responder en todos menos Bots; si no, solo en Bots.
type ReplyBots struct {
	ByDefault bool     `json:"byDefault"`
	Bots      []string `json:"bots"`
}

// ReplyAccessOf arma ReplyAccess con las identidades de los miembros.
func ReplyAccessOf(members []Identity) ReplyAccess {
	out := ReplyAccess{Members: map[string]string{}, Roles: map[string]ReplyBots{}}
	for _, m := range members {
		out.Members[m.UserID] = m.Role
		if m.IsOwner() || m.Role == "" {
			continue
		}
		if _, done := out.Roles[m.Role]; !done {
			byDefault, bots := m.BotsWith("conversations.create")
			out.Roles[m.Role] = ReplyBots{ByDefault: byDefault, Bots: bots}
		}
	}
	return out
}

// CanReply dice si ese usuario puede responder en ese bot. Quien no está entre los miembros no puede.
func (a ReplyAccess) CanReply(userID, botID string) bool {
	role, ok := a.Members[userID]
	if !ok {
		return false
	}
	if role == OwnerRole {
		return true
	}
	r, ok := a.Roles[role]
	if !ok {
		return false
	}
	return contains(r.Bots, botID) != r.ByDefault
}
