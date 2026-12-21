package models

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"time"
)

// Personal access tokens (PAT): only the SHA-256 goes to the database; the text appears once, at creation.
const TokenPrefix = "lnvr_"

const tokenTouchEvery = time.Minute // last_used_at changes at most once a minute (SQLite has a single writer)

func newToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return TokenPrefix + base64.RawURLEncoding.EncodeToString(raw), nil
}

func hashToken(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

type TokenRecord struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedBy  string     `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  *time.Time `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

func fmtTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func parseTime(s sql.NullString) *time.Time {
	if !s.Valid {
		return nil
	}
	t, err := time.Parse(time.RFC3339, s.String)
	if err != nil {
		return nil
	}
	return &t
}

func (s *Store) CreateToken(name, createdBy string, expiresAt *time.Time) (string, TokenRecord, error) {
	plain, err := newToken()
	if err != nil {
		return "", TokenRecord{}, err
	}
	now := time.Now().UTC().Truncate(time.Second)
	var exp any
	if expiresAt != nil {
		exp = fmtTime(*expiresAt)
	}
	res, err := s.db.Exec(`INSERT INTO tokens (name, prefix, hash, created_by, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?)`, name, plain[:8], hashToken(plain), createdBy, fmtTime(now), exp)
	if err != nil {
		return "", TokenRecord{}, err
	}
	id, _ := res.LastInsertId()
	rec := TokenRecord{ID: id, Name: name, Prefix: plain[:8], CreatedBy: createdBy, CreatedAt: now, ExpiresAt: expiresAt}
	return plain, rec, nil
}

func (s *Store) ListTokens() ([]TokenRecord, error) {
	rows, err := s.db.Query(`SELECT id, name, prefix, created_by, created_at, expires_at, last_used_at FROM tokens ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []TokenRecord{}
	for rows.Next() {
		var r TokenRecord
		var created string
		var exp, used sql.NullString
		if err := rows.Scan(&r.ID, &r.Name, &r.Prefix, &r.CreatedBy, &created, &exp, &used); err != nil {
			return nil, err
		}
		if t := parseTime(sql.NullString{String: created, Valid: true}); t != nil {
			r.CreatedAt = *t
		}
		r.ExpiresAt, r.LastUsedAt = parseTime(exp), parseTime(used)
		list = append(list, r)
	}
	return list, rows.Err()
}

func (s *Store) DeleteToken(id int64) error {
	res, err := s.db.Exec(`DELETE FROM tokens WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("token não encontrado: %w", ErrNotFound)
	}
	return nil
}

// LookupToken checks the token (unknown, deleted or expired = false) and records its use, at most once a minute.
func (s *Store) LookupToken(plain string, now time.Time) (TokenRecord, bool) {
	if len(plain) <= len(TokenPrefix) {
		return TokenRecord{}, false
	}
	var r TokenRecord
	var created string
	var exp, used sql.NullString
	err := s.db.QueryRow(`SELECT id, name, prefix, created_by, created_at, expires_at, last_used_at FROM tokens WHERE hash = ?`,
		hashToken(plain)).Scan(&r.ID, &r.Name, &r.Prefix, &r.CreatedBy, &created, &exp, &used)
	if err != nil {
		return TokenRecord{}, false
	}
	r.ExpiresAt, r.LastUsedAt = parseTime(exp), parseTime(used)
	if r.ExpiresAt != nil && !now.Before(*r.ExpiresAt) {
		return TokenRecord{}, false
	}
	if r.LastUsedAt == nil || now.Sub(*r.LastUsedAt) >= tokenTouchEvery {
		s.db.Exec(`UPDATE tokens SET last_used_at = ? WHERE id = ?`, fmtTime(now), r.ID)
		t := now.UTC()
		r.LastUsedAt = &t
	}
	return r, true
}
