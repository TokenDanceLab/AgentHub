package domain

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"sync"
	"time"
)

var (
	uuidMu     sync.Mutex
	lastUUIDMs int64
	lastSeq    uint16
)

// NowMillis returns the current UTC Unix timestamp in milliseconds.
func NowMillis() int64 {
	return time.Now().UTC().UnixMilli()
}

// NewUUIDv7 returns a canonical lowercase RFC 9562 UUIDv7 string that is
// monotonically ordered within the same process.
func NewUUIDv7() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("domain: crypto/rand unavailable: " + err.Error())
	}

	uuidMu.Lock()
	ms := time.Now().UTC().UnixMilli()
	if ms < 0 {
		ms = 0
	}
	if ms <= lastUUIDMs {
		ms = lastUUIDMs
		lastSeq++
		if lastSeq > 0x0fff {
			ms++
			lastUUIDMs = ms
			lastSeq = 0
		}
	} else {
		lastUUIDMs = ms
		lastSeq = binary.BigEndian.Uint16(b[6:8]) & 0x0fff
	}
	seq := lastSeq
	uuidMu.Unlock()

	b[0] = byte(ms >> 40)
	b[1] = byte(ms >> 32)
	b[2] = byte(ms >> 24)
	b[3] = byte(ms >> 16)
	b[4] = byte(ms >> 8)
	b[5] = byte(ms)

	// Version 7 (0b0111) + 12-bit monotonic sequence.
	binary.BigEndian.PutUint16(b[6:8], 0x7000|(seq&0x0fff))
	// Variant RFC 4122/9562 (0b10xx).
	b[8] = (b[8] & 0x3f) | 0x80

	var dst [36]byte
	hex.Encode(dst[0:8], b[0:4])
	dst[8] = '-'
	hex.Encode(dst[9:13], b[4:6])
	dst[13] = '-'
	hex.Encode(dst[14:18], b[6:8])
	dst[18] = '-'
	hex.Encode(dst[19:23], b[8:10])
	dst[23] = '-'
	hex.Encode(dst[24:36], b[10:16])
	return string(dst[:])
}

// IsValidUUIDv7 reports whether s is a canonical lowercase UUIDv7 string.
func IsValidUUIDv7(s string) bool {
	if len(s) != 36 {
		return false
	}
	if s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return false
	}
	if s[14] != '7' {
		return false
	}
	switch s[19] {
	case '8', '9', 'a', 'b':
	default:
		return false
	}
	for i := 0; i < 36; i++ {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			continue
		}
		if !isLowerHex(s[i]) {
			return false
		}
	}
	return true
}

// IsValidDigest reports whether s is a lowercase 64-character SHA-256 hex digest.
func IsValidDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < 64; i++ {
		if !isLowerHex(s[i]) {
			return false
		}
	}
	return true
}

func isLowerHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')
}
