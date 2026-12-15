package identity

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	argonPrefix = "$argon2id$v=19$m=65536,t=3,p=1$"
	// The unknown-account path does the same KDF and comparison. No user can
	// authenticate with this value: issuance separately requires a real row.
	dummyHash        = argonPrefix + "AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	MaxPasswordBytes = 1024
)

func validNewPassword(password string) bool {
	return len(password) <= MaxPasswordBytes && utf8.ValidString(password) && utf8.RuneCountInString(password) >= 12
}

func derive(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 3, 64*1024, 1, 32)
}

func hashPassword(password string) string {
	var salt [16]byte
	rand.Read(salt[:])
	enc := base64.RawStdEncoding
	return argonPrefix + enc.EncodeToString(salt[:]) + "$" + enc.EncodeToString(derive(password, salt[:]))
}

func verifyPassword(encoded, password string) bool {
	body, ok := strings.CutPrefix(encoded, argonPrefix)
	if !ok || len(body) != 22+1+43 || len(password) > MaxPasswordBytes {
		return false
	}
	s, h, ok := strings.Cut(body, "$")
	enc := base64.RawStdEncoding.Strict()
	salt, err := enc.DecodeString(s)
	if !ok || err != nil || len(salt) != 16 {
		return false
	}
	digest, err := enc.DecodeString(h)
	return err == nil && len(digest) == 32 && subtle.ConstantTimeCompare(derive(password, salt), digest) == 1
}

// Only the hash is stored. The CSRF proof is reproducible for GET /me, but
// neither a leaked proof nor a database row can be presented as a session.
type tokenMaterial [32]byte

func newToken() tokenMaterial {
	var t tokenMaterial
	rand.Read(t[:])
	return t
}

func (t tokenMaterial) encode() string { return base64.RawURLEncoding.EncodeToString(t[:]) }

func parseToken(s string) (tokenMaterial, bool) {
	var t tokenMaterial
	if len(s) != base64.RawURLEncoding.EncodedLen(len(t)) {
		return t, false
	}
	n, err := base64.RawURLEncoding.Strict().Decode(t[:], []byte(s))
	return t, err == nil && n == len(t)
}

func (t tokenMaterial) hash() []byte {
	h := sha256.Sum256(t[:])
	return h[:]
}

func (t tokenMaterial) csrf() string {
	m := hmac.New(sha256.New, t[:])
	m.Write([]byte("ymt.csrf.v1"))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}
