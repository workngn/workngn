package accounts

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/argon2"
)

// Argon2id is slow and uses 19 MB of memory on purpose, so guessing is expensive.
// These are the settings OWASP recommends.
const (
	hashMemory  = 19 * 1024 // KB
	hashRounds  = 2
	hashThreads = 1
	hashLength  = 32
)

// newMemory and newRounds are for new passwords. Only a program that "go test" has built uses less, because
// most tests sign people up, and with -race each password took almost a second. Nothing can choose this
// in the real server: the Go tools decide it when they build.
var newMemory, newRounds = cost(testing.Testing())

func cost(inTest bool) (memory, rounds uint32) {
	if inTest {
		return 64, 1
	}
	return hashMemory, hashRounds
}

// hashing allows 4 at a time, so many sign-ins at once can't use up the memory.
var hashing = make(chan struct{}, 4)

// hashPassword returns the settings, a random salt and the hash as one text.
// The salt makes equal passwords look different.
func hashPassword(password string) string {
	salt := make([]byte, 16)
	rand.Read(salt) // never fails
	encode := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version,
		newMemory, newRounds, hashThreads, encode(salt),
		encode(argon(password, salt, newRounds, newMemory, hashThreads, hashLength)))
}

// passwordMatches uses the settings stored in the hash, so old passwords
// keep working if we choose stronger settings later.
func passwordMatches(stored, password string) bool {
	var version, memory, rounds uint32
	var threads uint8
	parts := strings.Split(stored, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &rounds, &threads); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false
	}
	got := argon(password, salt, rounds, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

func argon(password string, salt []byte, rounds, memory uint32, threads uint8, length uint32) []byte {
	hashing <- struct{}{}
	defer func() { <-hashing }()
	return argon2.IDKey([]byte(password), salt, rounds, memory, threads, length)
}

// nobodysHash is checked when an email has no account. The answer then takes as long
// as for a real account, so the time doesn't show who has one.
var nobodysHash = sync.OnceValue(func() string { return hashPassword(rand.Text()) })
