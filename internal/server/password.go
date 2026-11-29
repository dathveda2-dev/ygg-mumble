package server

import (
	"crypto/rand"
	"math/big"
	"os/exec"
	"runtime"
	"strings"
)

const passwordAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"

// PasswordGenMethod returns a human-readable description of the active CSPRNG.
func PasswordGenMethod() string {
	if runtime.GOOS == "linux" {
		if _, err := exec.LookPath("openssl"); err == nil {
			return "OpenSSL (openssl rand)"
		}
	}
	if runtime.GOOS == "windows" {
		return "Windows CSPRNG (crypto/rand)"
	}
	return "Go CSPRNG (crypto/rand)"
}

// GeneratePassword generates a cryptographically secure random password.
// On Linux, it uses `openssl rand -base64 32` (falling back to crypto/rand if unavailable).
// On Windows and other platforms, it uses crypto/rand (BCryptGenRandom on Windows).
func GeneratePassword(length int) (string, error) {
	if length <= 0 {
		length = 16
	}

	if runtime.GOOS == "linux" {
		if out, err := exec.Command("openssl", "rand", "-base64", "32").Output(); err == nil {
			cleaned := strings.NewReplacer("+", "", "/", "", "=", "", "\n", "", "\r", "", " ", "").Replace(string(out))
			if len(cleaned) >= length {
				return cleaned[:length], nil
			}
		}
	}

	var b strings.Builder
	b.Grow(length)
	max := big.NewInt(int64(len(passwordAlphabet)))
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b.WriteByte(passwordAlphabet[n.Int64()])
	}
	return b.String(), nil
}
