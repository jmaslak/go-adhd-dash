// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package users

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io/fs"
	"strings"
)

// NewAPIKey makes an API key, which lets a program with no password read a
// user's tasks: at least 128 random bits, in lower-case letters and digits
// with none that look alike, as it may be typed from a screen.
func NewAPIKey() string { return strings.ToLower(rand.Text()) }

// hashAPIKey is key as it is kept. A key is too random to be guessed from
// its hash, so it needs no slow one, as a password does.
func hashAPIKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// SetAPIKey sets the API key of the user with ID id, in place of any other,
// or with "" removes it. Only its hash is kept.
func (s *Store) SetAPIKey(id int, key string) error {
	return s.Update(func(list *[]User, _ func() int) error {
		for i := range *list {
			if u := &(*list)[i]; u.ID == id {
				u.APIKeyHash = ""
				if key != "" {
					u.APIKeyHash = hashAPIKey(key)
				}
				return nil
			}
		}
		return ErrNoUser
	})
}

// APIUser is the user whose API key is key; ok is false for no one's, and
// for that of a restricted or new user, who has no tasks to see.
func (s *Store) APIUser(key string) (u User, ok bool, err error) {
	s.mu.Lock()
	f, err := s.read()
	s.mu.Unlock()
	if errors.Is(err, fs.ErrNotExist) {
		return User{}, false, nil
	}
	if err != nil {
		return User{}, false, err
	}
	hash := []byte(hashAPIKey(key))
	for _, u := range f.Users {
		if u.APIKeyHash != "" && !u.Restricted && !u.NewUser && subtle.ConstantTimeCompare([]byte(u.APIKeyHash), hash) == 1 {
			return u, true, nil
		}
	}
	return User{}, false, nil
}
