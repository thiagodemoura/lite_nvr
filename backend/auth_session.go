package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"
)

var b64 = base64.RawURLEncoding

// signValue devolve base64url(payload) + "." + base64url(HMAC-SHA256).
func signValue(key, payload []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write(payload)
	return b64.EncodeToString(payload) + "." + b64.EncodeToString(mac.Sum(nil))
}

// verifyValue confere a assinatura (comparação em tempo constante) e devolve o payload.
func verifyValue(key []byte, value string) ([]byte, bool) {
	parts := strings.Split(value, ".")
	if len(parts) != 2 {
		return nil, false
	}
	payload, err := b64.DecodeString(parts[0])
	if err != nil {
		return nil, false
	}
	sig, err := b64.DecodeString(parts[1])
	if err != nil {
		return nil, false
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(payload)
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return nil, false
	}
	return payload, true
}

type sessionClaims struct {
	Sub    string `json:"sub"`    // e-mail (google) ou "admin"
	Method string `json:"method"` // "google" | "admin"
	Exp    int64  `json:"exp"`    // unix, segundos
}

func newSession(key []byte, sub, method string, exp time.Time) string {
	payload, _ := json.Marshal(sessionClaims{Sub: sub, Method: method, Exp: exp.Unix()})
	return signValue(key, payload)
}

func readSession(key []byte, value string, now time.Time) (sessionClaims, bool) {
	payload, ok := verifyValue(key, value)
	if !ok {
		return sessionClaims{}, false
	}
	var c sessionClaims
	if json.Unmarshal(payload, &c) != nil || c.Sub == "" || now.Unix() >= c.Exp {
		return sessionClaims{}, false
	}
	return c, true
}
