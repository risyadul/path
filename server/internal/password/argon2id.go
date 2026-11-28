// Package password hashes dashboard passwords with argon2id and encodes them
// in the PHC string format: $argon2id$v=19$m=<KiB>,t=<passes>,p=<lanes>$<salt>$<hash>.
package password

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Params are the argon2id cost settings. Defaults follow the OWASP minimum
// (19 MiB, two passes, one lane) so concurrent logins fit small containers.
type Params struct {
	MemoryKiB uint32
	Passes    uint32
	Lanes     uint8
}

var DefaultParams = Params{MemoryKiB: 19 * 1024, Passes: 2, Lanes: 1}

const (
	saltBytes = 16
	keyBytes  = 32
	// Bounds for stored hashes so a corrupted row cannot exhaust memory or CPU.
	maxMemoryKiB = 256 * 1024
	maxPasses    = 10
	// MaxLength caps the input before hashing; argon2 accepts any length.
	MaxLength = 1024
)

var (
	ErrMismatch  = errors.New("password does not match")
	ErrMalformed = errors.New("malformed password hash")
	ErrTooLong   = fmt.Errorf("password exceeds %d bytes", MaxLength)
)

// Hash derives a new encoded argon2id hash with a random salt.
func Hash(password string, params Params) (string, error) {
	if len(password) > MaxLength {
		return "", ErrTooLong
	}
	salt := make([]byte, saltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, params.Passes, params.MemoryKiB, params.Lanes, keyBytes)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, params.MemoryKiB, params.Passes, params.Lanes,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

// Verify checks a password against an encoded hash in constant time.
// It returns nil on a match, ErrMismatch on a wrong password, and ErrMalformed
// when the stored hash cannot be parsed.
func Verify(encoded, password string) error {
	params, salt, want, err := decode(encoded)
	if err != nil {
		return err
	}
	if len(password) > MaxLength {
		return ErrMismatch
	}
	got := argon2.IDKey([]byte(password), salt, params.Passes, params.MemoryKiB, params.Lanes, uint32(len(want)))
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return ErrMismatch
	}
	return nil
}

func decode(encoded string) (Params, []byte, []byte, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return Params{}, nil, nil, ErrMalformed
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return Params{}, nil, nil, ErrMalformed
	}
	var params Params
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &params.MemoryKiB, &params.Passes, &params.Lanes); err != nil {
		return Params{}, nil, nil, ErrMalformed
	}
	if params.MemoryKiB < 8*uint32(params.Lanes) || params.MemoryKiB > maxMemoryKiB ||
		params.Passes < 1 || params.Passes > maxPasses || params.Lanes < 1 {
		return Params{}, nil, nil, ErrMalformed
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 8 {
		return Params{}, nil, nil, ErrMalformed
	}
	key, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(key) < 16 || len(key) > 64 {
		return Params{}, nil, nil, ErrMalformed
	}
	return params, salt, key, nil
}
