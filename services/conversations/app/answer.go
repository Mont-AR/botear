package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/jackc/pgx/v5"
)

const (
	// answerTimeout es lo máximo que se atiende un mensaje. El motor tiene su propio límite, más corto.
	answerTimeout = 3 * time.Minute
	// maxPending es hasta cuándo tiene sentido responder un mensaje que quedó esperando.
	maxPending = time.Hour
	// maxAnswering es cuántas conversaciones de una consulta se atienden a la vez.
	maxAnswering = 32
	// idleInterval es cada cuánto se miran los mensajes sin responder si no se consulta a los bots.
	idleInterval = 5 * time.Second
)

// keyLocks es un candado por clave, que no ocupa una conexión a la base mientras espera.
type keyLocks struct {
	mu   sync.Mutex
	held map[string]*keyLock
}

type keyLock struct {
	slot  chan struct{}
	users int
}

// lock toma el candado de key. Sin wait, si está ocupado devuelve nil.
func (l *keyLocks) lock(key string, wait bool) (unlock func()) {
	l.mu.Lock()
	k := l.held[key]
	if k != nil && !wait {
		l.mu.Unlock()
		return nil
	}
	if k == nil {
		k = &keyLock{slot: make(chan struct{}, 1)}
		if l.held == nil {
			l.held = map[string]*keyLock{}
		}
		l.held[key] = k
	}
	k.users++
	l.mu.Unlock()
	k.slot <- struct{}{}
	return func() {
		<-k.slot
		l.mu.Lock()
		defer l.mu.Unlock()
		if k.users--; k.users == 0 {
			delete(l.held, key)
		}
	}
}

// Process guarda los eventos y responde los que le tocan al bot. Un evento repetido se descarta. Si
// devuelve un error, alguno no se guardó y se puede reintentar. Una vez guardados, lo que falle después lo
// retoma PollOnce. Termina aunque se cancele ctx.
func (a *App) Process(ctx context.Context, bot RuntimeBot, events ...Event) error {
	ctx = context.WithoutCancel(ctx)
	pending, err := a.saveAll(ctx, bot, events)
	a.attendAll(ctx, bot, pending)
	return err
}

// save guarda el mensaje y dice si el bot lo tiene que responder.
func (a *App) save(ctx context.Context, bot RuntimeBot, ev Event) (convID string, answer bool, err error) {
	ev.clean()
	if (ev.Type != "message" && ev.Type != "unsupported") || ev.Contact.ID == "" || ev.ExternalID == "" {
		return "", false, nil
	}
	body := ev.Text
	if ev.Type == "unsupported" || body == "" {
		body = "(unsupported message)"
	}
	err = pgx.BeginFunc(ctx, a.DB, func(tx pgx.Tx) error {
		var handledBy string
		if err := tx.QueryRow(ctx, `INSERT INTO conversations (id, org_id, bot_id, contact_id, contact_name, contact_handle)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (bot_id, contact_id) DO UPDATE SET
				contact_name = COALESCE(NULLIF(EXCLUDED.contact_name, ''), conversations.contact_name),
				contact_handle = COALESCE(NULLIF(EXCLUDED.contact_handle, ''), conversations.contact_handle)
			RETURNING id, handled_by`,
			svc.NewID("c"), bot.OrgID, bot.ID, ev.Contact.ID, ev.Contact.Name, ev.Contact.Handle).Scan(&convID, &handledBy); err != nil {
			return err
		}
		answer = ev.Type == "message" && ev.Text != "" && handledBy == "bot" && bot.Active
		tag, err := tx.Exec(ctx, `INSERT INTO messages (id, conversation_id, bot_id, direction, author_kind, body, external_id, pending_at)
			VALUES ($1, $2, $3, 'in', 'contact', $4, $5, CASE WHEN $6 THEN now() END)
			ON CONFLICT (bot_id, external_id) WHERE external_id IS NOT NULL DO NOTHING`,
			svc.NewID("m"), convID, bot.ID, body, ev.ExternalID, answer)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			answer = false // repetido
			return nil
		}
		_, err = tx.Exec(ctx, `UPDATE conversations SET last_inbound_at = now(), updated_at = now() WHERE id = $1`, convID)
		return err
	})
	return convID, answer && err == nil, err
}

// attend responde en orden los mensajes pendientes de una conversación. Si otro la está atendiendo,
// espera a que termine o, sin wait, la deja para la próxima.
func (a *App) attend(ctx context.Context, bot RuntimeBot, convID string, wait bool) {
	unlock := a.locks.lock(convID, wait)
	if unlock == nil {
		return
	}
	defer unlock()
	for {
		more, err := a.answerNext(ctx, bot, convID)
		if err != nil {
			slog.Warn("conversations: el mensaje queda pendiente", "bot", bot.ID, "error", err)
			return
		}
		if !more {
			return
		}
	}
}

// answerNext responde el mensaje pendiente más viejo. Si devuelve un error, el mensaje sigue pendiente.
// La base no se retiene mientras contestan el motor ni el servicio de mensajería.
func (a *App) answerNext(ctx context.Context, bot RuntimeBot, convID string) (more bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, answerTimeout)
	defer cancel()
	var msgID, text, contactID, handledBy string
	var node *string
	var variables json.RawMessage
	var started, late bool
	err = a.DB.QueryRow(ctx, `SELECT m.id, m.body, m.started_at IS NOT NULL, m.pending_at < now() - $2::interval,
			c.contact_id, c.current_node, c.variables, c.handled_by
		FROM messages m JOIN conversations c ON c.id = m.conversation_id
		WHERE m.conversation_id = $1 AND m.pending_at IS NOT NULL ORDER BY m.created_at, m.id LIMIT 1`, convID, maxPending.String()).
		Scan(&msgID, &text, &started, &late, &contactID, &node, &variables, &handledBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// drop deja el mensaje guardado y sin responder.
	drop := func(reason string, cause error) (bool, error) {
		if reason != "" {
			slog.Error("conversations: "+reason, "bot", bot.ID, "error", cause)
		}
		_, err := a.DB.Exec(ctx, `UPDATE messages SET pending_at = NULL, started_at = NULL WHERE id = $1`, msgID)
		return true, err
	}
	switch {
	case handledBy != "bot" || !bot.Active:
		return drop("", nil)
	case started:
		return drop("se cortó mientras respondía; no se repite, porque el paso pudo llamar a una API", nil)
	case late:
		return drop("un mensaje esperó demasiado", nil)
	}

	def, err := a.Deps.Flow(ctx, bot.OrgID, bot.FlowID)
	if permanent(err) {
		return drop("no se pudo responder", err)
	}
	if err != nil {
		return false, err
	}
	if _, err := a.DB.Exec(ctx, `UPDATE messages SET started_at = now() WHERE id = $1`, msgID); err != nil {
		return false, err
	}
	res, err := a.step(ctx, bot, def, node, variables, text)
	var call *svc.CallError
	if errors.As(err, &call) && call.NotSent {
		// El motor no llegó a recibirlo: se reintenta entero.
		if _, dbErr := a.DB.Exec(ctx, `UPDATE messages SET started_at = NULL WHERE id = $1`, msgID); dbErr != nil {
			return false, dbErr
		}
		return false, err
	}
	if err != nil {
		return drop("no se pudo responder", err)
	}
	// El motor puede tardar: si mientras tanto pausaron el bot, el mensaje queda guardado sin responder.
	if now, err := a.Deps.Bot(ctx, bot.ID); permanent(err) || err == nil && !now.Active {
		return drop("", nil)
	}
	ids, err := a.record(ctx, bot, convID, msgID, res)
	if err != nil {
		return false, err
	}
	for i, id := range ids {
		var options []string
		if i == len(ids)-1 {
			options = res.Options
		}
		status, sendErr := a.send(ctx, bot, contactID, res.Replies[i], options)
		a.finishSend(ctx, id, status, sendErr)
	}
	return true, nil
}

// finishSend guarda cómo salió un envío. Aunque se haya vencido el plazo: el contacto ya lo recibió.
func (a *App) finishSend(ctx context.Context, id, status string, sendErr *string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if _, err := a.DB.Exec(ctx, `UPDATE messages SET status = $2, error = $3 WHERE id = $1`, id, status, sendErr); err != nil {
		slog.Error("conversations: no se guardó el resultado de un envío", "message", id, "error", err)
	}
}

// step le pide la respuesta al motor. Los pasos de API y de IA usan de verdad las conexiones de la
// organización del bot. Si lo guardado de la conversación no entra en un pedido, empieza de nuevo: si
// no, el contacto no recibiría una respuesta nunca más.
func (a *App) step(ctx context.Context, bot RuntimeBot, def json.RawMessage, node *string, variables json.RawMessage, text string) (stepResult, error) {
	ask := func(state map[string]any) (res stepResult, err error) {
		err = a.Engine.Do(ctx, http.MethodPost, "/v1/flows/step", nil, map[string]any{
			"flow": def, "state": state, "input": text, "apiMode": "live", "aiMode": "live", "orgId": bot.OrgID,
		}, &res)
		return res, err
	}
	res, err := ask(map[string]any{"nodeId": node, "variables": variables})
	var call *svc.CallError
	if errors.As(err, &call) && call.Status == http.StatusRequestEntityTooLarge && call.Code == codeTooLarge {
		slog.Warn("conversations: la conversación guardada es demasiado grande y empieza de nuevo", "bot", bot.ID)
		res, err = ask(map[string]any{"nodeId": nil, "variables": map[string]any{}})
	}
	res.clean()
	return res, err
}

// codeTooLarge es el código con el que el motor rechaza un pedido muy grande, antes de ejecutar nada.
const codeTooLarge = "too_large"

// record guarda el paso nuevo y las respuestas, antes de enviarlas: si algo se corta en el medio, no
// se mandan dos veces. Devuelve los ids de lo que hay que enviar; ninguno si ya no le toca al bot.
func (a *App) record(ctx context.Context, bot RuntimeBot, convID, msgID string, res stepResult) ([]string, error) {
	var ids []string
	err := pgx.BeginFunc(ctx, a.DB, func(tx pgx.Tx) error {
		var handledBy string
		err := tx.QueryRow(ctx, `SELECT handled_by FROM conversations WHERE id = $1 FOR UPDATE`, convID).Scan(&handledBy)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // la borraron mientras tanto
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE messages SET pending_at = NULL, started_at = NULL WHERE id = $1`, msgID); err != nil {
			return err
		}
		if handledBy != "bot" {
			return nil // la tomó una persona
		}
		for _, text := range res.Replies {
			id := svc.NewID("m")
			if _, err := tx.Exec(ctx, `INSERT INTO messages (id, conversation_id, bot_id, direction, author_kind, body, status)
				VALUES ($1, $2, $3, 'out', 'bot', $4, 'sending')`, id, convID, bot.ID, text); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		handled := "bot"
		if res.Handoff {
			handled = "waiting"
		}
		_, err = tx.Exec(ctx, `UPDATE conversations SET current_node = $2, variables = $3, handled_by = $4, updated_at = now() WHERE id = $1`,
			convID, res.State.NodeID, res.State.Variables, handled)
		return err
	})
	if err != nil {
		return nil, err
	}
	return ids, nil
}

// PollOnce retoma lo que quedó sin responder y consulta una vez a cada bot en modo consulta. Los bots y
// los contactos se atienden a la vez: uno lento no demora a los demás.
func (a *App) PollOnce(ctx context.Context) {
	a.resume(ctx)
	bots, err := a.Deps.PollingBots(ctx)
	if err != nil {
		slog.Warn("conversations: no se pudo leer los bots", "error", err)
		return
	}
	each(bots, func(bot RuntimeBot) {
		if err := a.pollBot(ctx, bot); err != nil {
			slog.Warn("conversations: consulta", "bot", bot.ID, "error", err)
		}
	})
}

// each llama a fn con cada elemento, de a maxAnswering a la vez, y espera a que terminen.
func each[T any](items []T, fn func(T)) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, maxAnswering)
	for _, item := range items {
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			fn(item)
		}()
	}
	wg.Wait()
}

func (a *App) pollBot(ctx context.Context, bot RuntimeBot) error {
	pending, err := a.fetch(ctx, bot)
	a.attendAll(ctx, bot, pending)
	return err
}

// saveAll guarda los eventos y devuelve las conversaciones que hay que responder, también si falla alguno.
func (a *App) saveAll(ctx context.Context, bot RuntimeBot, events []Event) (pending []string, err error) {
	for _, ev := range events {
		convID, answer, err := a.save(ctx, bot, ev)
		if err != nil {
			return pending, err
		}
		if answer && !slices.Contains(pending, convID) {
			pending = append(pending, convID)
		}
	}
	return pending, nil
}

// attendAll responde esas conversaciones a la vez. Termina aunque se cancele ctx.
func (a *App) attendAll(ctx context.Context, bot RuntimeBot, conversations []string) {
	each(conversations, func(convID string) { a.attend(context.WithoutCancel(ctx), bot, convID, true) })
}

// fetch guarda los mensajes nuevos de un bot, avanza el cursor y devuelve las conversaciones que hay
// que responder. Si el bot ya se está consultando, no hace nada.
func (a *App) fetch(ctx context.Context, bot RuntimeBot) (pending []string, err error) {
	if _, busy := a.polling.LoadOrStore(bot.ID, true); busy {
		return nil, nil
	}
	defer a.polling.Delete(bot.ID)
	var cursor string
	err = a.DB.QueryRow(ctx, `SELECT cursor FROM poll_cursors WHERE bot_id = $1`, bot.ID).Scan(&cursor)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	var res struct {
		Events []Event `json:"events"`
		Cursor string  `json:"cursor"`
	}
	if err := a.connector(bot).Do(ctx, http.MethodPost, "/v1/poll", nil, map[string]any{"config": bot.Config, "cursor": cursor}, &res); err != nil {
		return nil, err
	}
	// Si falla, el cursor no avanza y la próxima consulta los vuelve a traer.
	pending, err = a.saveAll(ctx, bot, res.Events)
	if err != nil {
		return pending, err
	}
	if res.Cursor != "" && res.Cursor != cursor {
		_, err = a.DB.Exec(ctx, `INSERT INTO poll_cursors (bot_id, cursor) VALUES ($1, $2)
			ON CONFLICT (bot_id) DO UPDATE SET cursor = $2, updated_at = now()`, bot.ID, res.Cursor)
		return pending, err
	}
	return pending, nil
}

// resume responde lo que quedó pendiente porque un servicio no contestaba o Botear se detuvo, y marca
// como fallidos los envíos de los que nunca se supo el resultado.
func (a *App) resume(ctx context.Context) {
	if _, err := a.DB.Exec(ctx, `UPDATE messages SET status = 'failed', error = 'Botear could not confirm that this message was sent.'
		WHERE status = 'sending' AND created_at < now() - $1::interval`, (2 * answerTimeout).String()); err != nil {
		slog.Warn("conversations: envíos sin confirmar", "error", err)
		return
	}
	type waiting struct{ convID, botID string }
	rows, err := a.DB.Query(ctx, `SELECT conversation_id, bot_id FROM messages WHERE pending_at IS NOT NULL
		GROUP BY conversation_id, bot_id ORDER BY min(created_at) LIMIT 200`)
	if err != nil {
		slog.Warn("conversations: mensajes pendientes", "error", err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (w waiting, err error) {
		return w, row.Scan(&w.convID, &w.botID)
	})
	if err != nil {
		slog.Warn("conversations: mensajes pendientes", "error", err)
		return
	}
	each(list, func(w waiting) {
		bot, err := a.Deps.Bot(ctx, w.botID)
		if permanent(err) {
			bot = RuntimeBot{ID: w.botID} // ya no existe: figura como inactivo y no se responde
		} else if err != nil {
			return
		}
		a.attend(context.WithoutCancel(ctx), bot, w.convID, false)
	})
}

// RunPoller consulta cada intervalo hasta que se cancele ctx, y espera a que termine lo que se está
// respondiendo. Con every 0 no consulta a los bots: solo retoma lo pendiente.
func (a *App) RunPoller(ctx context.Context, every time.Duration) {
	turn := a.PollOnce
	if every <= 0 {
		turn, every = a.resume, idleInterval
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		// Sin esperar a la vuelta anterior: un contacto con una respuesta lenta no frena la consulta.
		wg.Add(1)
		go func() {
			defer wg.Done()
			turn(ctx)
		}()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
