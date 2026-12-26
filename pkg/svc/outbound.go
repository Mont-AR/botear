package svc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Outbound arma pedidos a servidores que eligió el usuario (APIs externas, proveedores de IA).
//
// Reglas:
//   - Solo http y https, sin usuario ni contraseña en la URL.
//   - Nunca a la propia máquina ni a direcciones link-local (169.254.x.x) ni a los metadatos de una nube.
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
	if v4 := embedded(ip); v4 != nil {
		return o.allowed(v4)
	}
	if inNets(metadataNets, ip) {
		return false
	}
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return false
	}
	if ip.IsPrivate() || inNets(sharedNets, ip) {
		return o.AllowLocal
	}
	return true
}

var (
	// metadataNets nunca se llaman: metadatos de nubes que no usan 169.254.169.254 (Oracle, Azure, Alibaba y
	// AWS por IPv6) y rangos que no son de ningún servidor.
	metadataNets = networks("0.0.0.0/8", "192.0.0.0/24", "168.63.129.16/32", "100.100.100.200/32", "fd00:ec2::254/128", "240.0.0.0/4")
	// sharedNets son redes internas que no cuenta IsPrivate: CGNAT, pruebas de red y NAT64 propio.
	sharedNets = networks("100.64.0.0/10", "198.18.0.0/15", "64:ff9b:1::/48")
	nat64      = networks("64:ff9b::/96")
	sixToFour  = networks("2002::/16")
)

func networks(cidrs ...string) []*net.IPNet {
	out := make([]*net.IPNet, len(cidrs))
	for i, cidr := range cidrs {
		_, n, err := net.ParseCIDR(cidr)
		if err != nil {
			panic(err)
		}
		out[i] = n
	}
	return out
}

func inNets(nets []*net.IPNet, ip net.IP) bool {
	return slices.ContainsFunc(nets, func(n *net.IPNet) bool { return n.Contains(ip) })
}

// embedded devuelve la dirección IPv4 a la que lleva una IPv6 de NAT64 o 6to4, o nil.
func embedded(ip net.IP) net.IP {
	switch v6 := ip.To16(); {
	case ip.To4() != nil || v6 == nil:
		return nil
	case inNets(nat64, ip):
		return net.IPv4(v6[12], v6[13], v6[14], v6[15])
	case inNets(sixToFour, ip):
		return net.IPv4(v6[2], v6[3], v6[4], v6[5])
	}
	return nil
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
		Proxy:             nil,
		DialContext:       dialer.DialContext,
		ForceAttemptHTTP2: true,
		// El cliente se arma para cada pedido: sin esto, su conexión quedaría abierta sin que nadie la use.
		DisableKeepAlives:     true,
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
