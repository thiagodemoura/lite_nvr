package models

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func tokenStore(t *testing.T) *Store {
	t.Helper()
	s, err := OpenStore(filepath.Join(t.TempDir(), "litenvr.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func lastUsed(t *testing.T, s *Store, id int64) string {
	t.Helper()
	var v *string
	if err := s.db.QueryRow(`SELECT last_used_at FROM tokens WHERE id=?`, id).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v == nil {
		return ""
	}
	return *v
}

func TestTokenHasPrefixAndIsUnique(t *testing.T) {
	a, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := newToken()
	if !strings.HasPrefix(a, TokenPrefix) || a == b {
		t.Fatalf("bad tokens: %q %q", a, b)
	}
	if len(a) < len(TokenPrefix)+40 {
		t.Fatalf("token too short: %d", len(a))
	}
}

func TestCreateTokenStoresOnlyHash(t *testing.T) {
	s := tokenStore(t)
	plain, rec, err := s.CreateToken("home assistant", "admin", nil)
	if err != nil {
		t.Fatal(err)
	}
	var hash, name, prefix, by string
	if err := s.db.QueryRow(`SELECT hash, name, prefix, created_by FROM tokens WHERE id=?`, rec.ID).Scan(&hash, &name, &prefix, &by); err != nil {
		t.Fatal(err)
	}
	if hash != hashToken(plain) {
		t.Fatalf("hash %q does not match hashToken(plain)", hash)
	}
	for _, col := range []string{hash, name, prefix, by} {
		if col == plain {
			t.Fatal("plaintext token stored in the database")
		}
	}
	if prefix != plain[:8] {
		t.Fatalf("prefix %q, want %q", prefix, plain[:8])
	}
}

func TestLookupToken(t *testing.T) {
	s := tokenStore(t)
	now := time.Now()
	valid, validRec, _ := s.CreateToken("valid", "admin", nil)
	past := now.Add(-time.Hour)
	expired, _, _ := s.CreateToken("expired", "admin", &past)
	future := now.Add(time.Hour)
	later, _, _ := s.CreateToken("later", "admin", &future)
	gone, goneRec, _ := s.CreateToken("gone", "admin", nil)
	if err := s.DeleteToken(goneRec.ID); err != nil {
		t.Fatal(err)
	}

	if rec, ok := s.LookupToken(valid, now); !ok || rec.ID != validRec.ID {
		t.Fatalf("valid token rejected: ok=%v rec=%+v", ok, rec)
	}
	if _, ok := s.LookupToken(later, now); !ok {
		t.Fatal("token with future expiry rejected")
	}
	for name, plain := range map[string]string{"expired": expired, "deleted": gone, "unknown": TokenPrefix + "nope", "empty": ""} {
		if _, ok := s.LookupToken(plain, now); ok {
			t.Fatalf("%s token was accepted", name)
		}
	}
}

func TestLookupTokenThrottlesLastUsed(t *testing.T) {
	s := tokenStore(t)
	plain, rec, _ := s.CreateToken("t", "admin", nil)
	t0 := time.Now().UTC().Truncate(time.Second)

	s.LookupToken(plain, t0)
	first := lastUsed(t, s, rec.ID)
	if first == "" {
		t.Fatal("last_used_at not set on first use")
	}
	s.LookupToken(plain, t0.Add(10*time.Second))
	if got := lastUsed(t, s, rec.ID); got != first {
		t.Fatalf("last_used_at moved after 10s: %q -> %q", first, got)
	}
	s.LookupToken(plain, t0.Add(61*time.Second))
	if got := lastUsed(t, s, rec.ID); got == first {
		t.Fatal("last_used_at did not move after 61s")
	}
}

func TestListTokensNeverReturnsSecret(t *testing.T) {
	s := tokenStore(t)
	plain, _, _ := s.CreateToken("one", "admin", nil)
	s.CreateToken("two", "alice@example.com", nil)

	list, err := s.ListTokens()
	if err != nil || len(list) != 2 {
		t.Fatalf("list: %v err=%v", list, err)
	}
	for _, r := range list {
		if strings.Contains(r.Name+r.Prefix+r.CreatedBy, plain) {
			t.Fatal("list exposes the token")
		}
	}
}

func TestDeleteTokenUnknownID(t *testing.T) {
	s := tokenStore(t)
	if err := s.DeleteToken(999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want errNotFound", err)
	}
}
