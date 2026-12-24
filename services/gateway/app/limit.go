package app

import (
	"fmt"
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
)

// Límite por IP para las rutas públicas de cuentas (entrar, registrarse, enlaces): una ráfaga
// de AuthBurst pedidos y después AuthPerMinute por minuto.
const (
	AuthBurst     = 20
	AuthPerMinute = 10
	maxTrackedIPs = 200000
	sweepEvery    = 5 * time.Second
	overflowKey   = "overflow"
)

// limiter es un balde de fichas por IP, en memoria. Con varias copias del gateway, cada una
// lleva su cuenta; el límite por correo de users sigue valiendo para todas.
type limiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	swept   time.Time
	burst   float64
	perSec  float64
	now     func() time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newLimiter(burst, perMinute int) *limiter {
	return &limiter{buckets: map[string]*bucket{}, burst: float64(burst), perSec: float64(perMinute) / 60, now: time.Now}
}

// allow descuenta una ficha; si no hay, dice cuánto esperar.
func (l *limiter) allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b, ok := l.buckets[key]
	if !ok && len(l.buckets) >= maxTrackedIPs {
		// Recorrer todo es caro: como mucho una vez cada sweepEvery.
		if now.Sub(l.swept) >= sweepEvery {
			l.sweep(now)
			l.swept = now
		} else {
			l.evictSome(now)
		}
		if len(l.buckets) >= maxTrackedIPs {
			key = overflowKey
			b, ok = l.buckets[key]
		}
	}
	if !ok {
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}
	b.tokens = math.Min(l.burst, b.tokens+now.Sub(b.last).Seconds()*l.perSec)
	b.last = now
	if b.tokens < 1 {
		return false, time.Duration((1 - b.tokens) / l.perSec * float64(time.Second))
	}
	b.tokens--
	return true, 0
}

// sweep olvida los baldes llenos. Si siguen siendo demasiados (un ataque desde muchas IP), las
// IP nuevas comparten un solo balde hasta que se liberen lugares: así nadie vacía la cuenta de
// una IP que ya venía frenada.
func (l *limiter) sweep(now time.Time) {
	for k, b := range l.buckets {
		if b.tokens+now.Sub(b.last).Seconds()*l.perSec >= l.burst {
			delete(l.buckets, k)
		}
	}
}

// evictSome olvida los baldes llenos entre los primeros que encuentra: hace lugar sin recorrer
// toda la tabla.
func (l *limiter) evictSome(now time.Time) {
	seen := 0
	for k, b := range l.buckets {
		if seen++; seen > 64 {
			return
		}
		if k != overflowKey && b.tokens+now.Sub(b.last).Seconds()*l.perSec >= l.burst {
			delete(l.buckets, k)
		}
	}
}

// clientIP es la IP de quien pide. Detrás de TrustProxy proxies, se toma de X-Forwarded-For la
// entrada que agregó el primero de ellos, contando desde el final: las de antes las puede
// inventar el cliente.
func (a *App) clientIP(r *http.Request) string {
	if a.TrustProxy > 0 {
		var parts []string
		for _, v := range r.Header.Values("X-Forwarded-For") {
			parts = append(parts, strings.Split(v, ",")...)
		}
		if i := len(parts) - a.TrustProxy; i >= 0 {
			if ip := net.ParseIP(strings.TrimSpace(parts[i])); ip != nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// limitKey agrupa las IPv6 por su /64: una sola conexión suele tener todas esas direcciones.
func limitKey(ip string) string {
	p := net.ParseIP(ip)
	if p == nil || p.To4() != nil {
		return ip
	}
	return p.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

// limited frena a una IP que pide demasiado en las rutas públicas de cuentas.
func (a *App) limited(next http.HandlerFunc) http.HandlerFunc {
	return a.limitedBy(a.authLimit, next)
}

// limitedBy es como limited, con otro balde.
func (a *App) limitedBy(l *limiter, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ok, wait := l.allow(limitKey(a.clientIP(r))); !ok {
			w.Header().Set("Retry-After", fmt.Sprint(int(math.Ceil(wait.Seconds()))))
			svc.Error(w, http.StatusTooManyRequests, svc.CodeRateLimited, "Too many attempts from your connection. Wait a minute and try again.")
			return
		}
		next(w, r)
	}
}
