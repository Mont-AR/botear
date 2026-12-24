package svc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// Outbound arma pedidos a servidores que eligió el usuario (APIs externas, proveedores de IA).
//
// Reglas:
//   - Solo http y https, sin usuario ni contraseña en la URL.
//   - Nunca a la propia máquina ni a direcciones link-local (169.254.x.x, donde suelen estar los metadatos de la nube).
//   - Red local (10.x, 172.16-31.x, 192.168.x, host.docker.internal) y http sin cifrar solo si AllowLocal,
//     que vale en modo local: ahí corren LM Studio o una API propia.
//   - Las direcciones se revisan al conectar, así que un nombre que cambia de dirección no se cuela.
//   - Sin redirecciones, con tiempo límite y respuesta de hasta MaxResponseBytes.
type Outbound struct {
	AllowLocal bool
	Timeout    time.Duration
	// MaxResponseBytes limita la respuesta; por defecto 1 MB.
	MaxResponseBytes int64
	// AllowLoopback deja llamar a 127.0.0.1. Solo para pruebas con httptest.
	AllowLoopback bool
}

// ErrBlockedAddress es un destino que estas reglas no permiten.
var ErrBlockedAddress = errors.New("this address isn't allowed")

// AllowLocalNetwork decide el valor por defecto: en modo local, sí; con BOTEAR_ALLOW_LOCAL_NETWORK se fuerza.
func AllowLocalNetwork() bool {
	switch strings.ToLower(Env("BOTEAR_ALLOW_LOCAL_NETWORK", "")) {
	case "true", "1", "yes":
		return true
	case "false", "0", "no":
		return false
	}
	return Env("BOTEAR_MODE", "local") == "local"
}

// CheckURL revisa una URL base antes de guardarla. Devuelve un mensaje para la interfaz, o "".
func (o Outbound) CheckURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "Enter a valid URL that starts with https://."
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "Keep the URL to the server and base path. Keys go in the secret."
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); ip != nil && !o.allowed(ip) {
		return "This address isn't allowed."
	}
	if strings.EqualFold(host, "localhost") {
		return "localhost is the Botear container itself. To reach your computer, use host.docker.internal."
	}
	if u.Scheme == "http" && !o.AllowLocal {
		return "The URL must use https://."
	}
	return ""
}

func (o Outbound) allowed(ip net.IP) bool {
	if o.AllowLoopback && ip.IsLoopback() {
		return true
	}
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return false
	}
	if ip.IsPrivate() || isCGNAT(ip) {
		return o.AllowLocal
	}
	return true
}

func isCGNAT(ip net.IP) bool {
	v4 := ip.To4()
	return v4 != nil && v4[0] == 100 && v4[1]&0xc0 == 64
}

// Client devuelve un cliente HTTP que aplica las reglas.
func (o Outbound) Client() *http.Client {
	dialer := &net.Dialer{
		Timeout: 5 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || !o.allowed(ip) {
				return ErrBlockedAddress
			}
			return nil
		},
	}
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          20,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: o.timeout(),
	}
	return &http.Client{
		Transport: transport,
		Timeout:   o.timeout(),
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (o Outbound) timeout() time.Duration {
	if o.Timeout > 0 {
		return o.Timeout
	}
	return 10 * time.Second
}

// Do manda el pedido y devuelve el estado y el cuerpo, cortado en MaxResponseBytes.
func (o Outbound) Do(ctx context.Context, req *http.Request) (int, []byte, error) {
	if req.URL.Scheme == "http" && !o.AllowLocal {
		return 0, nil, ErrBlockedAddress
	}
	res, err := o.Client().Do(req.WithContext(ctx))
	if err != nil {
		if errors.Is(err, ErrBlockedAddress) {
			return 0, nil, ErrBlockedAddress
		}
		return 0, nil, err
	}
	defer res.Body.Close()
	limit := o.MaxResponseBytes
	if limit <= 0 {
		limit = 1 << 20
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return 0, nil, err
	}
	if int64(len(body)) > limit {
		return res.StatusCode, nil, fmt.Errorf("the response is over %d bytes", limit)
	}
	return res.StatusCode, body, nil
}
