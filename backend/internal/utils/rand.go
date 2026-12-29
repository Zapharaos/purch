package utils

import (
	"crypto/rand"
	"math/big"
)

const (
	digitsCharset = "0123456789"
	charset       = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ" + digitsCharset
)

// RandStringWithCharset generates a cryptographically secure random string using the provided charset.
// Uses crypto/rand to ensure unpredictability — math/rand is explicitly avoided here because it is
// seeded deterministically and its output can be predicted by an attacker who knows the seed.
func RandStringWithCharset(length int, cs string) string {
	b := make([]byte, length)
	csLen := big.NewInt(int64(len(cs)))
	for i := range b {
		n, err := rand.Int(rand.Reader, csLen)
		if err != nil {
			panic("utils.RandStringWithCharset: crypto/rand failed: " + err.Error())
		}
		b[i] = cs[n.Int64()]
	}
	return string(b)
}

// RandString generates a cryptographically secure random string with the default charset ([A-Za-z0-9]).
func RandString(length int) string {
	return RandStringWithCharset(length, charset)
}

// RandDigitString generates a cryptographically secure random digit string ([0-9]).
func RandDigitString(length int) string {
	return RandStringWithCharset(length, digitsCharset)
}
