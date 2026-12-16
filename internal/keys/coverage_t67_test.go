package keys

import (
	"crypto/ecdh"
	"errors"
	"testing"
)

// SPEC 5.2, 8.2 T67: ошибка конструктора приватного ключа возвращается вызывающему.
func TestPublicKeyConstructorError(t *testing.T) {
	original := newPrivateKey
	defer func() { newPrivateKey = original }()
	boom := errors.New("invalid private key")
	newPrivateKey = func(data []byte) (*ecdh.PrivateKey, error) { return nil, boom }

	var key Key
	if _, err := key.Public(); !errors.Is(err, boom) {
		t.Fatalf("Public error = %v; want injected constructor error", err)
	}
}
