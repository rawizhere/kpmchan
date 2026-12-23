// Package identity turns addresses and tokens into values that are safe to store.
package identity

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
)

// Hasher makes author keys. Without the secret, a database leak does not reveal addresses.
type Hasher struct{ secret []byte }

func NewHasher(secret string) Hasher { return Hasher{[]byte(secret)} }

func (h Hasher) sum(kind, value string) []byte {
	mac := hmac.New(sha256.New, h.secret)
	mac.Write([]byte(kind + ":" + value))
	return mac.Sum(nil)
}

// Addr covers one IPv4 address or one IPv6 /64, which is what a provider gives a customer.
func (h Hasher) Addr(ip netip.Addr) []byte {
	ip = ip.Unmap().WithZone("")
	bits := 32
	if ip.Is6() {
		bits = 64
	}
	prefix, _ := ip.Prefix(bits)
	return h.sum("ip", prefix.String())
}

// Telegram makes the author key of a chat member, so bans work for them too.
func (h Hasher) Telegram(userID int64) []byte {
	return h.sum("tg", strconv.FormatInt(userID, 10))
}

// Tripcode proves that posts share a password. The secret keeps outsiders from guessing passwords offline.
func (h Hasher) Tripcode(password string) string {
	if password == "" {
		return ""
	}
	return "!" + base64.RawURLEncoding.EncodeToString(h.sum("trip", password))[:10]
}

// NewToken returns a random secret for a cookie.
func NewToken() string { return rand.Text() + rand.Text() }

// TokenHash is what the database keeps instead of the token.
func TokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// Resolver finds the visitor address behind reverse proxies.
type Resolver struct {
	Header  string
	Trusted []netip.Prefix
}

// ClientIP reads the header from right to left and stops at the first address that is not our proxy.
func (r Resolver) ClientIP(req *http.Request) (netip.Addr, error) {
	peer, err := netip.ParseAddrPort(req.RemoteAddr)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("remote address: %w", err)
	}
	ip := peer.Addr().Unmap()
	hops := strings.Split(strings.Join(req.Header.Values(r.Header), ","), ",")
	for i := len(hops) - 1; i >= 0 && r.trusts(ip); i-- {
		next, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		ip = next.Unmap()
	}
	return ip, nil
}

func (r Resolver) trusts(ip netip.Addr) bool {
	for _, p := range r.Trusted {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}
