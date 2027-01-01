package domain

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
)

// CommandHash computes the canonical SHA-256 digest of a repo-declared command string.
func CommandHash(commandText string) string {
	h := sha256.Sum256([]byte(commandText))
	return hex.EncodeToString(h[:])
}

// CommandPartsHash computes the canonical digest of an argv command, matching
// how repo-declared checks in agenthub.json are hashed.
func CommandPartsHash(parts []string) string {
	return CommandHash(strings.Join(parts, "\x00"))
}

func appendLengthPrefixed(dst []byte, s string) []byte {
	n := int64(len(s))
	if n < 0 || n > math.MaxUint32 {
		return nil
	}
	dst = binary.BigEndian.AppendUint32(dst, uint32(n))
	return append(dst, s...)
}

// TargetDigest encodes the exact delivery mode, project, target ref, and expected
// head commit bound to an approval decision (AHT1 format).
func TargetDigest(mode DeliveryMode, projectID, targetRef, expectedHead string) string {
	b := []byte("AHT1")
	for _, v := range []string{string(mode), projectID, targetRef, expectedHead} {
		b = appendLengthPrefixed(b, v)
		if b == nil {
			return ""
		}
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
