package github

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

const secretMaskContext = "gitgummy/oauth-client-secret/v1:"

// EncodeClientSecret masks a raw OAuth Client Secret with a random 16-byte salt
// and SHA-256 keystream so compiled binaries (.dmg / .exe) and build logs never
// contain the plaintext secret string.
func EncodeClientSecret(plain string) (string, error) {
	trimmed := strings.TrimSpace(plain)
	if trimmed == "" {
		return "", nil
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	src := []byte(trimmed)
	out := xorKeystream(salt, src)
	return fmt.Sprintf("xor:%s:%s", hex.EncodeToString(salt), hex.EncodeToString(out)), nil
}

// DecodeClientSecret reverses EncodeClientSecret at runtime in memory.
// If raw does not carry the "xor:" prefix, it is returned trimmed as-is.
func DecodeClientSecret(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if !strings.HasPrefix(trimmed, "xor:") {
		return trimmed
	}
	rest := strings.TrimPrefix(trimmed, "xor:")
	saltHex, cipherHex, ok := strings.Cut(rest, ":")
	if !ok || saltHex == "" || cipherHex == "" {
		return ""
	}
	salt, err := hex.DecodeString(saltHex)
	if err != nil || len(salt) == 0 {
		return ""
	}
	cipher, err := hex.DecodeString(cipherHex)
	if err != nil || len(cipher) == 0 {
		return ""
	}
	plain := xorKeystream(salt, cipher)
	return string(plain)
}

func xorKeystream(salt, input []byte) []byte {
	out := make([]byte, len(input))
	var block [32]byte
	for i := 0; i < len(input); i++ {
		if i%32 == 0 {
			h := sha256.New()
			_, _ = h.Write([]byte(secretMaskContext))
			_, _ = h.Write(salt)
			_, _ = h.Write([]byte{byte(i / 32)})
			sum := h.Sum(nil)
			copy(block[:], sum)
		}
		out[i] = input[i] ^ block[i%32]
	}
	return out
}
