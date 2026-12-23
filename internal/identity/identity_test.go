package identity

import (
	"bytes"
	"net/http"
	"net/netip"
	"testing"
)

func TestClientIP(t *testing.T) {
	r := Resolver{Header: "X-Forwarded-For", Trusted: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}}
	tests := []struct{ name, peer, header, want string }{
		{"direct visitor cannot forge the header", "203.0.113.5:1", "1.1.1.1", "203.0.113.5"},
		{"one proxy", "10.0.0.1:1", "198.51.100.7", "198.51.100.7"},
		{"forged left part", "10.0.0.1:1", "1.1.1.1, 198.51.100.7, 10.0.0.2", "198.51.100.7"},
		{"no header", "10.0.0.1:1", "", "10.0.0.1"},
		{"garbage", "10.0.0.1:1", "198.51.100.7, evil", "10.0.0.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := &http.Request{RemoteAddr: tt.peer, Header: http.Header{"X-Forwarded-For": {tt.header}}}
			got, err := r.ClientIP(req)
			if err != nil || got.String() != tt.want {
				t.Errorf("got %v, %v, want %s", got, err, tt.want)
			}
		})
	}
}

func TestAddrGroupsIPv6ByNetwork(t *testing.T) {
	h := NewHasher("secret")
	sum := func(s string) []byte { return h.Addr(netip.MustParseAddr(s)) }
	if !bytes.Equal(sum("2001:db8::1"), sum("2001:db8::ffff")) {
		t.Error("one /64 must share a key")
	}
	if bytes.Equal(sum("2001:db8::1"), sum("2001:db8:0:1::1")) {
		t.Error("different /64 must differ")
	}
	if !bytes.Equal(sum("192.0.2.1"), sum("::ffff:192.0.2.1")) {
		t.Error("mapped IPv4 must match plain IPv4")
	}
}

func TestPassword(t *testing.T) {
	hash := HashPassword("correct")
	if !CheckPassword(hash, "correct") || CheckPassword(hash, "wrong") || CheckPassword("", "no such account") {
		t.Error("password check is broken")
	}
}
