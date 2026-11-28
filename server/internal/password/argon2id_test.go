package password

import (
	"errors"
	"strings"
	"testing"
)

var testParams = Params{MemoryKiB: 64, Passes: 1, Lanes: 1}

func TestHashAndVerify(t *testing.T) {
	encoded, err := Hash("correct horse battery staple", testParams)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(encoded, "$argon2id$v=19$m=64,t=1,p=1$") {
		t.Fatalf("unexpected encoding %q", encoded)
	}
	if err := Verify(encoded, "correct horse battery staple"); err != nil {
		t.Fatalf("matching password: %v", err)
	}
	if err := Verify(encoded, "wrong"); !errors.Is(err, ErrMismatch) {
		t.Fatalf("wrong password: got %v, want ErrMismatch", err)
	}
	again, err := Hash("correct horse battery staple", testParams)
	if err != nil {
		t.Fatal(err)
	}
	if again == encoded {
		t.Fatal("two hashes of the same password share a salt")
	}
}

func TestKnownVector(t *testing.T) {
	// Generated with the reference argon2 CLI: echo -n password | argon2 somesalt -id -t 2 -m 16 -p 1 -l 32.
	const encoded = "$argon2id$v=19$m=65536,t=2,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc"
	if err := Verify(encoded, "password"); err != nil {
		t.Fatalf("reference vector: %v", err)
	}
}

func TestVerifyRejectsMalformedHashes(t *testing.T) {
	tests := []string{
		"",
		"plain",
		"$argon2i$v=19$m=64,t=1,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc",
		"$argon2id$v=16$m=64,t=1,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc",
		"$argon2id$v=19$m=999999999,t=1,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc",
		"$argon2id$v=19$m=64,t=99,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc",
		"$argon2id$v=19$m=64,t=1,p=0$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc",
		"$argon2id$v=19$m=64,t=1,p=1$!!$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc",
		"$argon2id$v=19$m=64,t=1,p=1$c29tZXNhbHQ$c2hvcnQ",
	}
	for _, encoded := range tests {
		if err := Verify(encoded, "password"); !errors.Is(err, ErrMalformed) {
			t.Errorf("Verify(%q) = %v, want ErrMalformed", encoded, err)
		}
	}
}

func TestLengthLimit(t *testing.T) {
	long := strings.Repeat("x", MaxLength+1)
	if _, err := Hash(long, testParams); !errors.Is(err, ErrTooLong) {
		t.Fatalf("Hash: got %v, want ErrTooLong", err)
	}
	encoded, err := Hash("short", testParams)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(encoded, long); !errors.Is(err, ErrMismatch) {
		t.Fatalf("Verify: got %v, want ErrMismatch", err)
	}
}
