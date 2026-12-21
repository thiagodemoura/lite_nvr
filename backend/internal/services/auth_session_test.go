package services

import (
	"strings"
	"testing"
	"time"
)

var testKey = []byte("0123456789abcdef0123456789abcdef")

func TestSessionRoundTrip(t *testing.T) {
	now := time.Now()
	value := NewSession(testKey, "alice@example.com", "google", now.Add(time.Hour))

	claims, ok := readSession(testKey, value, now)
	if !ok {
		t.Fatal("valid session rejected")
	}
	if claims.Sub != "alice@example.com" || claims.Method != "google" {
		t.Fatalf("got claims %+v", claims)
	}
}

func TestSessionRejectsTamperedPayload(t *testing.T) {
	now := time.Now()
	value := NewSession(testKey, "alice@example.com", "google", now.Add(time.Hour))
	other := NewSession(testKey, "mallory@example.com", "google", now.Add(time.Hour))
	forged := strings.SplitN(other, ".", 2)[0] + "." + strings.SplitN(value, ".", 2)[1]

	if _, ok := readSession(testKey, forged, now); ok {
		t.Fatal("payload swapped under another signature was accepted")
	}
}

func TestSessionRejectsWrongKey(t *testing.T) {
	now := time.Now()
	value := NewSession(testKey, "admin", "admin", now.Add(time.Hour))

	if _, ok := readSession([]byte("a-completely-different-key-123456"), value, now); ok {
		t.Fatal("session signed with another key was accepted")
	}
}

func TestSessionRejectsExpired(t *testing.T) {
	now := time.Now()
	value := NewSession(testKey, "admin", "admin", now.Add(time.Hour))

	if _, ok := readSession(testKey, value, now.Add(time.Hour+time.Second)); ok {
		t.Fatal("expired session was accepted")
	}
}

func TestVerifyValueRejectsMalformed(t *testing.T) {
	for _, v := range []string{"", "nodot", ".", "a.b.c", "!!!.!!!", "abc."} {
		if _, ok := VerifyValue(testKey, v); ok {
			t.Fatalf("malformed value %q was accepted", v)
		}
	}
}
