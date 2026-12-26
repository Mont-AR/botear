package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// oauthLocal hace lo que OpenCode o Claude Code en la computadora de la persona: encuentra el servidor de autorización desde el 401
// del MCP, se registra, la persona aprueba en Botear y usa y renueva el token.
func oauthLocal() {
	criterio("Entrar al MCP desde el navegador: la app se registra, la persona aprueba, y el token anda, se renueva y se corta al desconectar", func() error {
		const redirect = "http://127.0.0.1:19876/callback"
		const verifier = "verificador-pkce-del-e2e-con-mas-de-cuarenta-y-tres-caracteres"
		sum := sha256.Sum256([]byte(verifier))
		challenge := base64.RawURLEncoding.EncodeToString(sum[:])

		// La persona usa Botear en localhost:8080; en esta prueba, ese puerto es el gateway.
		const local = "http://localhost:8080"
		u, err := url.Parse(gateway)
		if err != nil {
			return err
		}
		cliente := &http.Client{
			Timeout: 70 * time.Second,
			Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, u.Host)
			}},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
		// Los pedidos de la pantalla, con la sesión que abrió la fase.
		pantalla := func(path string, body any) resp {
			b, _ := json.Marshal(body)
			req, _ := http.NewRequest("POST", local+"/api"+path, bytes.NewReader(b))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Botear-Client", "e2e")
			for _, c := range client.Jar.Cookies(u) {
				req.AddCookie(c)
			}
			res, err := cliente.Do(req)
			if err != nil {
				return resp{Body: []byte(err.Error())}
			}
			defer res.Body.Close()
			out, _ := io.ReadAll(res.Body)
			return resp{Code: res.StatusCode, Body: out}
		}
		get := func(u string, v any) error {
			res, err := cliente.Get(u)
			if err != nil {
				return err
			}
			defer res.Body.Close()
			if res.StatusCode != 200 {
				return fmt.Errorf("GET %s: %d", u, res.StatusCode)
			}
			return json.NewDecoder(res.Body).Decode(v)
		}
		// El 401 dice dónde están los metadatos.
		req, _ := http.NewRequest("POST", local+"/mcp", strings.NewReader(`{}`))
		res, err := cliente.Do(req)
		if err != nil {
			return err
		}
		res.Body.Close()
		challengeHeader := res.Header.Get("WWW-Authenticate")
		_, after, ok := strings.Cut(challengeHeader, `resource_metadata="`)
		if res.StatusCode != 401 || !ok {
			return fmt.Errorf("401 del MCP: %d %q", res.StatusCode, challengeHeader)
		}
		metaURL, _, _ := strings.Cut(after, `"`)
		var prm struct {
			Resource             string
			AuthorizationServers []string `json:"authorization_servers"`
		}
		if err := get(metaURL, &prm); err != nil {
			return err
		}
		if prm.Resource != local+"/mcp" || len(prm.AuthorizationServers) != 1 {
			return fmt.Errorf("metadatos del recurso: %+v", prm)
		}
		var as struct {
			Issuer                string
			AuthorizationEndpoint string `json:"authorization_endpoint"`
			TokenEndpoint         string `json:"token_endpoint"`
			RegistrationEndpoint  string `json:"registration_endpoint"`
		}
		if err := get(prm.AuthorizationServers[0]+"/.well-known/oauth-authorization-server", &as); err != nil {
			return err
		}

		if as.Issuer != local {
			return fmt.Errorf("emisor: %q", as.Issuer)
		}
		res, err = cliente.Post(as.RegistrationEndpoint, "application/json",
			strings.NewReader(`{"client_name":"App de prueba","redirect_uris":["`+redirect+`"],"token_endpoint_auth_method":"none"}`))
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode != 201 {
			return fmt.Errorf("registrar la app: %d", res.StatusCode)
		}
		var reg struct {
			ClientID string `json:"client_id"`
		}
		if err := json.NewDecoder(res.Body).Decode(&reg); err != nil {
			return err
		}

		params := url.Values{"response_type": {"code"}, "client_id": {reg.ClientID}, "redirect_uri": {redirect}, "code_challenge": {challenge},
			"code_challenge_method": {"S256"}, "state": {"e2e"}, "scope": {"mcp"}, "resource": {prm.Resource}}
		res, err = cliente.Get(as.AuthorizationEndpoint + "?" + params.Encode())
		if err != nil {
			return err
		}
		res.Body.Close()
		if res.StatusCode != 302 || !strings.HasPrefix(res.Header.Get("Location"), "/#/authorize?") {
			return fmt.Errorf("autorizar: %d %q", res.StatusCode, res.Header.Get("Location"))
		}

		// La persona, con su sesión, aprueba en la pantalla de Botear.
		pedido := map[string]string{"responseType": "code", "clientId": reg.ClientID, "redirectUri": redirect, "codeChallenge": challenge,
			"codeChallengeMethod": "S256", "state": "e2e", "scope": "mcp", "resource": prm.Resource}
		r := pantalla("/oauth/check", pedido)
		if err := expect(r, 200, "revisar el pedido"); err != nil {
			return err
		}
		if !strings.Contains(string(r.Body), "127.0.0.1:19876") {
			return fmt.Errorf("la pantalla no dice a dónde vuelve: %s", r.Body)
		}
		r = pantalla("/oauth/approve", pedido)
		if err := expect(r, 200, "aprobar"); err != nil {
			return err
		}
		var approved struct{ RedirectTo string }
		r.json(&approved)
		back, _ := url.Parse(approved.RedirectTo)
		if back.Host != "127.0.0.1:19876" || back.Query().Get("state") != "e2e" || back.Query().Get("code") == "" {
			return fmt.Errorf("vuelta: %s", approved.RedirectTo)
		}

		tokenCall := func(form url.Values) (int, map[string]any) {
			res, err := cliente.PostForm(as.TokenEndpoint, form)
			if err != nil {
				return 0, nil
			}
			defer res.Body.Close()
			b, _ := io.ReadAll(res.Body)
			var out map[string]any
			_ = json.Unmarshal(b, &out)
			return res.StatusCode, out
		}
		code, tokens := tokenCall(url.Values{"grant_type": {"authorization_code"}, "code": {back.Query().Get("code")}, "redirect_uri": {redirect},
			"client_id": {reg.ClientID}, "code_verifier": {verifier}, "resource": {prm.Resource}})
		if code != 200 {
			return fmt.Errorf("cambiar el código: %d %v", code, tokens)
		}
		access, _ := tokens["access_token"].(string)
		listar := func(token string) int {
			code, out := mcpLlamar(token, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
			if code == 200 {
				if tools, _ := out["result"].(map[string]any)["tools"].([]any); len(tools) != 2 {
					return -1
				}
			}
			return code
		}
		if c := listar(access); c != 200 {
			return fmt.Errorf("MCP con el token de la app: %d", c)
		}
		code, renewed := tokenCall(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tokens["refresh_token"].(string)}, "client_id": {reg.ClientID}})
		if code != 200 {
			return fmt.Errorf("renovar: %d %v", code, renewed)
		}
		if listar(access) != 401 || listar(renewed["access_token"].(string)) != 200 {
			return fmt.Errorf("después de renovar, el token viejo tiene que dejar de andar y el nuevo andar")
		}

		var apps struct{ Apps []struct{ ID, Name string } }
		api("GET", "/me/apps", nil).json(&apps)
		if len(apps.Apps) != 1 || apps.Apps[0].Name != "App de prueba" {
			return fmt.Errorf("apps conectadas: %+v", apps)
		}
		if err := expect(api("DELETE", "/me/apps/"+apps.Apps[0].ID, nil), 204, "desconectar"); err != nil {
			return err
		}
		if c := listar(renewed["access_token"].(string)); c != 401 {
			return fmt.Errorf("después de desconectar, el MCP respondió %d", c)
		}
		return nil
	})
}
