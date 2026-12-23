package identity

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	argonTime    = 2
	argonMemory  = 19 * 1024
	argonThreads = 1
	argonKey     = 32
	hashPrefix   = "argon2id$v=19$m=19456,t=2,p=1"
)

// hashing slots cap the memory that parallel logins can take.
var hashing = make(chan struct{}, 4)

var absent = HashPassword("no such account")

func derive(password string, salt []byte) []byte {
	hashing <- struct{}{}
	defer func() { <-hashing }()
	return argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKey)
}

func HashPassword(password string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	enc := base64.RawStdEncoding
	return fmt.Sprintf("%s$%s$%s", hashPrefix, enc.EncodeToString(salt), enc.EncodeToString(derive(password, salt)))
}

// CheckPassword spends the same time when the account does not exist and hash is empty.
func CheckPassword(hash, password string) bool {
	known := hash != ""
	if !known {
		hash = absent
	}
	salted, ok := strings.CutPrefix(hash, hashPrefix+"$")
	if !ok {
		return false
	}
	salt64, key64, _ := strings.Cut(salted, "$")
	salt, err1 := base64.RawStdEncoding.DecodeString(salt64)
	key, err2 := base64.RawStdEncoding.DecodeString(key64)
	if err1 != nil || err2 != nil {
		return false
	}
	return subtle.ConstantTimeCompare(derive(password, salt), key) == 1 && known
}
