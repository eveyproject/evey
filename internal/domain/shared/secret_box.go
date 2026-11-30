package shared

import "errors"

// ErrSecretKeyUnavailable refuses a secret write while the master key is not
// loaded: a secret is never stored in clear.
var ErrSecretKeyUnavailable = errors.New("the secrets master key is not loaded, secrets cannot be saved")

// SecretBox encrypts the secrets stored in the database. aad names where the
// value lives, so a sealed value only opens in its own place.
type SecretBox interface {
	// Seal encrypts plaintext; "" stays "". ErrSecretKeyUnavailable without a key.
	Seal(aad, plaintext string) (string, error)
	// Open returns the clear value. A value that is not sealed (written before
	// encryption) comes back as is. ok is false when a sealed value cannot be
	// decrypted: the caller treats the secret as unset.
	Open(aad, value string) (plain string, ok bool)
}
