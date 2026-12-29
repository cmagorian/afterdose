package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"

	"gorm.io/gorm/schema"
)

// secret is a GORM serializer that stores a field as encrypted JSON.
// Tag a field with gorm:"serializer:secret;type:text" to use it.
type secret struct {
	aead cipher.AEAD
}

func newSecret(key []byte) (secret, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return secret{}, err
	}
	aead, err := cipher.NewGCM(block)
	return secret{aead: aead}, err
}

// Value encrypts the field for writing.
func (s secret) Value(_ context.Context, _ *schema.Field, _ reflect.Value, fieldValue any) (any, error) {
	plain, err := json.Marshal(fieldValue)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return base64.StdEncoding.EncodeToString(s.aead.Seal(nonce, nonce, plain, nil)), nil
}

// Scan decrypts the field after reading.
func (s secret) Scan(ctx context.Context, field *schema.Field, dst reflect.Value, dbValue any) error {
	sealed, err := base64.StdEncoding.DecodeString(fmt.Sprint(text(dbValue)))
	if err != nil {
		return err
	}
	size := s.aead.NonceSize()
	if len(sealed) < size {
		return nil
	}
	plain, err := s.aead.Open(nil, sealed[:size], sealed[size:], nil)
	if err != nil {
		return err
	}
	value := reflect.New(field.FieldType)
	if err := json.Unmarshal(plain, value.Interface()); err != nil {
		return err
	}
	return field.Set(ctx, dst, value.Elem().Interface())
}

// text normalizes what the drivers return for a text column.
func text(dbValue any) string {
	switch v := dbValue.(type) {
	case []byte:
		return string(v)
	case string:
		return v
	default:
		return ""
	}
}
