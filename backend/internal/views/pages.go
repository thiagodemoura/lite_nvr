package views

import (
	"fmt"
	"html"
	"net/http"
)

// browserPage answers with a page (not JSON): these addresses are opened by the browser, through a link.
func BrowserPage(w http.ResponseWriter, code int, title, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>LiteNVR</title><body style="font-family:system-ui;margin:3rem">`+
		`<h2>%s</h2><p>%s</p><p><a href="/">Voltar</a></p>`, html.EscapeString(title), html.EscapeString(msg))
}

// deny: Google answered, but this account does not get in (e-mail not on the list, not verified, or a wrong nonce).
func Deny(w http.ResponseWriter) {
	BrowserPage(w, http.StatusForbidden, "Acesso não autorizado", "Esta conta do Google não está na lista de acesso do LiteNVR.")
}

// googleUnavailable: a failure on Google's side or in the configuration, never "account not on the list".
func GoogleUnavailable(w http.ResponseWriter) {
	BrowserPage(w, http.StatusBadGateway, "Não foi possível entrar com o Google",
		"Não foi possível falar com o Google agora. Volte e entre com usuário e senha, ou tente de novo mais tarde.")
}
