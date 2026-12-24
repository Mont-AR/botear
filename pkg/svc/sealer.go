package svc

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
)

// Sealer cifra secretos (tokens de bots, claves de APIs y de IA) con AES-256-GCM.
// El id del dueño del secreto va como dato asociado: un secreto copiado a otro registro no se descifra.
type Sealer struct{ aead cipher.AEAD }

// NewSealer recibe la clave en hexadecimal (32 bytes, BOTEAR_SECRET_KEY).
func NewSealer(hexKey string) (*Sealer, error) {
	key, err := hex.DecodeString(hexKey)
	if err != nil || len(key) != 32 {
		return nil, errors.New("BOTEAR_SECRET_KEY tiene que ser 32 bytes en hexadecimal (64 caracteres)")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Sealer{aead: aead}, nil
}

// Seal cifra un mapa de secretos.
func (s *Sealer) Seal(ownerID string, secrets map[string]string) ([]byte, error) {
	plain, err := json.Marshal(secrets)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return s.aead.Seal(nonce, nonce, plain, []byte(ownerID)), nil
}

// Open descifra lo que guardó Seal. Sin datos, devuelve un mapa vacío.
func (s *Sealer) Open(ownerID string, sealed []byte) (map[string]string, error) {
	out := map[string]string{}
	if len(sealed) == 0 {
		return out, nil
	}
	n := s.aead.NonceSize()
	if len(sealed) < n {
		return nil, errors.New("secretos dañados")
	}
	plain, err := s.aead.Open(nil, sealed[:n], sealed[n:], []byte(ownerID))
	if err != nil {
		return nil, errors.New("no se pudieron descifrar los secretos")
	}
	return out, json.Unmarshal(plain, &out)
}
