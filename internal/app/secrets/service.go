// Package secrets owns the encryption of the secrets stored in the database:
// the master key state, sealing on write, opening at the point of use, and
// the boot sweep that encrypts what was stored in clear.
package secrets

import (
	"errors"
	"log/slog"

	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/secretbox"
)

// Service is the process's SecretBox. Without a key (file present but
// unusable) every Seal is refused and only clear legacy values open.
type Service struct {
	ring    *secretbox.Keyring
	keyErr  error
	created bool
}

var _ shared.SecretBox = (*Service)(nil)

// New wraps a loaded key file.
func New(res secretbox.LoadResult) *Service {
	return &Service{ring: res.Keyring, keyErr: res.Err, created: res.Created}
}

// Load reads or creates the key file at path; it never fails the boot.
func Load(path string) *Service {
	res := secretbox.LoadOrCreate(path)
	switch {
	case res.Err != nil:
		slog.Error("secrets: master key unusable, secrets cannot be saved until it is fixed",
			slog.String("path", path), slog.Any("err", res.Err))
	case res.Created:
		slog.Info("secrets: master key created, keep it with your backups", slog.String("path", path))
	}
	if res.Keyring == nil && res.Err == nil {
		res.Err = secretbox.ErrNoKey
	}
	return New(res)
}

// KeyOK reports whether a master key is loaded.
func (s *Service) KeyOK() bool { return s != nil && s.ring != nil }

// KeyError says why no key is loaded, "" when one is.
func (s *Service) KeyError() string {
	if s == nil {
		return secretbox.ErrNoKey.Error()
	}
	if s.keyErr != nil {
		return s.keyErr.Error()
	}
	return ""
}

// KeyID is the id of the key new secrets are sealed with.
func (s *Service) KeyID() string {
	if s == nil {
		return ""
	}
	return s.ring.CurrentKID()
}

// KeyCreated reports whether this boot created the key file.
func (s *Service) KeyCreated() bool { return s != nil && s.created }

// Seal encrypts a secret for storage. A value already sealed is stored as it
// is (a caller writing back what it read), "" stays "".
func (s *Service) Seal(aad, plaintext string) (string, error) {
	if plaintext == "" || secretbox.IsSealed(plaintext) {
		return plaintext, nil
	}
	if !s.KeyOK() {
		return "", shared.ErrSecretKeyUnavailable
	}
	return s.ring.Seal(aad, plaintext)
}

// Open returns the clear value of a stored secret; see shared.SecretBox.
func (s *Service) Open(aad, value string) (string, bool) {
	if !secretbox.IsSealed(value) {
		return value, true
	}
	if !s.KeyOK() {
		return "", false
	}
	plain, err := s.ring.Open(aad, value)
	if err != nil {
		return "", false
	}
	return plain, true
}

// Readable reports whether a stored value can be used: clear, empty, or
// sealed with a key this server holds and in this place.
func (s *Service) Readable(aad, value string) bool {
	_, ok := s.Open(aad, value)
	return ok
}

// needsReseal: sealed and opened, but with an older key than the current one.
func (s *Service) needsReseal(value string) bool {
	kid, ok := secretbox.KeyID(value)
	return ok && s.KeyOK() && kid != s.ring.CurrentKID()
}

// IsKeyUnavailable reports a write refused for want of a key.
func IsKeyUnavailable(err error) bool { return errors.Is(err, shared.ErrSecretKeyUnavailable) }
