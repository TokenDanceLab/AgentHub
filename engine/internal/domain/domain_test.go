package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestNewUUIDv7MonotonicAndValid(t *testing.T) {
	prev := ""
	for i := 0; i < 64; i++ {
		id := NewUUIDv7()
		if !IsValidUUIDv7(id) {
			t.Fatalf("generated invalid UUIDv7: %q", id)
		}
		if prev != "" && id <= prev {
			t.Fatalf("UUIDv7 not strictly increasing: prev=%q cur=%q", prev, id)
		}
		prev = id
	}
}

func TestIsValidUUIDv7RejectsMalformed(t *testing.T) {
	bad := []string{
		"",
		"not-a-uuid",
		strings.ToUpper(NewUUIDv7()),          // uppercase not canonical
		"019b76da-8000-4000-8000-000000000001", // v4, not v7
		"019b76da-8000-7000-0000-000000000001", // wrong variant
		"019b76da-8000-7000-8000-00000000000g", // non-hex
	}
	for _, s := range bad {
		if IsValidUUIDv7(s) {
			t.Errorf("expected IsValidUUIDv7(%q) = false", s)
		}
	}
}

func TestIsValidDigest(t *testing.T) {
	good := strings.Repeat("a1", 32)
	if !IsValidDigest(good) {
		t.Fatalf("expected valid digest %q", good)
	}
	for _, bad := range []string{"", strings.Repeat("a", 63), strings.Repeat("A", 64), strings.Repeat("g", 64)} {
		if IsValidDigest(bad) {
			t.Errorf("expected IsValidDigest(%q) = false", bad)
		}
	}
}

func TestDomainErrors(t *testing.T) {
	cause := errors.New("boom")
	err := WrapError(ErrCodeStaleRevision, "revision changed", cause)
	if !HasCode(err, ErrCodeStaleRevision) {
		t.Fatalf("expected code %s, got %s", ErrCodeStaleRevision, CodeOf(err))
	}
	if !errors.Is(err, cause) {
		t.Fatalf("expected wrapped cause to match errors.Is")
	}
	if CodeOf(errors.New("plain")) != "" {
		t.Fatalf("expected empty code for plain error")
	}
}
