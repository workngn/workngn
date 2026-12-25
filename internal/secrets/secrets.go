// Package secrets encrypts what the database must not show, such as the key of an AI service.
// The key for that is a setting of the server and never in the database.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"log/slog"
	"strings"
)

var (
	ErrNoKey     = errors.New("SECRETS_KEY is not set")
	ErrBrokenKey = errors.New("SECRETS_KEY is not a key that `server new-secrets-key` made")
	// ErrCannotOpen means that the secret was sealed with another key or for another place, or was changed.
	ErrCannotOpen = errors.New("the secret can't be opened with this SECRETS_KEY")
)

const (
	hidden  = "[hidden]"
	keySize = 32 // bytes, for AES-256
)

// Text is a secret. However it is printed, logged or put into JSON, it shows "[hidden]".
// It holds a pointer, because fmt can't call our methods on a private field and prints what is
// in there. So it finds only an address.
type Text struct{ value *string }

func NewText(value string) Text { return Text{&value} }

// Reveal returns the secret itself. Call it only where the secret is used.
func (t Text) Reveal() string {
	if t.value == nil {
		return ""
	}
	return *t.value
}

func (Text) String() string               { return hidden }
func (Text) LogValue() slog.Value         { return slog.StringValue(hidden) }
func (Text) MarshalText() ([]byte, error) { return []byte(hidden), nil }

// NewKey makes a value for the setting SECRETS_KEY.
func NewKey() Text {
	key := make([]byte, keySize)
	rand.Read(key) // it never fails
	return NewText(base64.RawURLEncoding.EncodeToString(key))
}

// Place says where a secret belongs. A secret that was copied to another place doesn't open there.
type Place struct{ data []byte }

// At makes a place from what it is for and the IDs of where it belongs.
func At(parts ...string) Place {
	var data []byte
	for _, part := range parts { // with its length, so ("ab", "c") isn't ("a", "bc")
		data = binary.BigEndian.AppendUint32(data, uint32(len(part)))
		data = append(data, part...)
	}
	return Place{data}
}

// Box encrypts and opens secrets. Create it with NewBox.
type Box struct {
	cipher  cipher.AEAD
	problem error
}

// NewBox also works with a missing or broken key, because the rest of the server doesn't need one.
// Then Problem, Seal and Open say what is wrong.
func NewBox(key Text) *Box {
	text := strings.TrimSpace(key.Reveal())
	if text == "" {
		return &Box{problem: ErrNoKey}
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(text)
	if err != nil || len(raw) != keySize {
		return &Box{problem: ErrBrokenKey}
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return &Box{problem: ErrBrokenKey}
	}
	sealer, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return &Box{problem: ErrBrokenKey}
	}
	return &Box{cipher: sealer}
}

// Problem returns ErrNoKey, ErrBrokenKey or nil.
func (b *Box) Problem() error { return b.problem }

// Seal encrypts a secret for one place.
func (b *Box) Seal(place Place, text Text) ([]byte, error) {
	if b.problem != nil {
		return nil, b.problem
	}
	return b.cipher.Seal(nil, nil, []byte(text.Reveal()), place.data), nil
}

// Open returns the secret that was sealed for this place.
func (b *Box) Open(place Place, sealed []byte) (Text, error) {
	if b.problem != nil {
		return Text{}, b.problem
	}
	text, err := b.cipher.Open(nil, nil, sealed, place.data)
	if err != nil {
		return Text{}, ErrCannotOpen
	}
	return NewText(string(text)), nil
}
