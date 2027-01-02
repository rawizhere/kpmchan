package kpopmaxxing

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"golang.org/x/image/webp"
)

const (
	MaxPosterWidth  = 4096
	MaxPosterHeight = 6144
	MaxPosterBytes  = 5 * 1024 * 1024
)

// SlotMeta keeps how a 2026 picture was placed in its frame: pixel size, zoom and offset.
type SlotMeta struct {
	Auto    bool    `json:"auto,omitempty"`
	Width   float64 `json:"iw,omitempty"`
	Height  float64 `json:"ih,omitempty"`
	Zoom    float64 `json:"z,omitempty"`
	OffsetX float64 `json:"ox,omitempty"`
	OffsetY float64 `json:"oy,omitempty"`
}

type BallotState struct {
	Theme string              `json:"theme,omitempty"`
	Texts map[string]string   `json:"texts"`
	Slots map[string]SlotMeta `json:"slots,omitempty"`
}

type Ballot struct {
	ID       string            `json:"id"`
	State    BallotState       `json:"state"`
	Images   map[string]string `json:"images,omitempty"`
	Excluded bool              `json:"excluded,omitempty"`
}

type Answer struct {
	NomSlug string
	FormID  string
	Nick    string
	Place   int
	Points  int
	Key     string
	Artist  string
	Name    string
	Who     string
	Image   string
	Note    string
	Artists []ArtistInfo
}

// GenerateEditSecret creates a 256-bit random bearer token and its SHA-256 verifier.
func GenerateEditSecret() (raw string, hash []byte, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", nil, err
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(raw))
	return raw, sum[:], nil
}

// VerifyEditSecret compares SHA-256(raw) against hash in constant time.
func VerifyEditSecret(raw string, hash []byte) bool {
	if raw == "" || len(hash) != sha256.Size {
		return false
	}
	sum := sha256.Sum256([]byte(raw))
	return subtle.ConstantTimeCompare(sum[:], hash) == 1
}

func Author(state BallotState) string {
	raw := strings.TrimSpace(state.Texts["avatar-cap"])
	raw = strings.TrimLeft(raw, "@")
	return strings.TrimSpace(raw)
}

// ComputeFillPercent returns the 0..100 completion percentage across enabled required slots.
func ComputeFillPercent(s SeasonSchema, state BallotState) int {
	items := FillItems(s)
	if len(items) == 0 {
		return 0
	}
	// Half a percent rounds up, as in editor.js.
	return (200*CountFilled(items, state.Texts) + len(items)) / (2 * len(items))
}

// IsCounted reports a ballot with a nickname, enough answers and something besides the avatar.
func IsCounted(s SeasonSchema, b Ballot) bool {
	if b.Excluded || Author(b.State) == "" || ComputeFillPercent(s, b.State) < s.MinFill {
		return false
	}
	fields, slots := BallotKeys(s)
	for k, v := range b.State.Texts {
		if fields[k] && k != "avatar-cap" && strings.TrimSpace(v) != "" {
			return true
		}
	}
	for slot := range b.Images {
		if slot = strings.TrimSuffix(slot, "-img"); slots[slot] && slot != "avatar" {
			return true
		}
	}
	return false
}

// StateHash computes a canonical SHA-256 digest to skip unchanged autosave writes.
func StateHash(state BallotState) []byte {
	type kv struct {
		K string `json:"k"`
		V string `json:"v"`
	}
	type skv struct {
		K string   `json:"k"`
		V SlotMeta `json:"v"`
	}
	texts := make([]kv, 0, len(state.Texts))
	for k, v := range state.Texts {
		texts = append(texts, kv{K: k, V: v})
	}
	sort.Slice(texts, func(i, j int) bool { return texts[i].K < texts[j].K })

	slots := make([]skv, 0, len(state.Slots))
	for k, v := range state.Slots {
		slots = append(slots, skv{K: k, V: v})
	}
	sort.Slice(slots, func(i, j int) bool { return slots[i].K < slots[j].K })

	canon := struct {
		Theme string `json:"theme"`
		Texts []kv   `json:"texts"`
		Slots []skv  `json:"slots"`
	}{
		Theme: state.Theme,
		Texts: texts,
		Slots: slots,
	}
	b, _ := json.Marshal(canon)
	sum := sha256.Sum256(b)
	return sum[:]
}

// ValidatePosterWebP verifies WebP magic bytes, size cap, and decoded image dimensions.
func ValidatePosterWebP(data []byte) (width, height int, err error) {
	if len(data) == 0 {
		return 0, 0, errors.New("poster image is empty")
	}
	if len(data) > MaxPosterBytes {
		return 0, 0, fmt.Errorf("poster exceeds %d bytes", MaxPosterBytes)
	}
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return 0, 0, errors.New("poster must be a valid WebP image")
	}
	cfg, err := webp.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, fmt.Errorf("invalid WebP poster: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, errors.New("poster has invalid dimensions")
	}
	if cfg.Width > MaxPosterWidth || cfg.Height > MaxPosterHeight {
		return 0, 0, fmt.Errorf("poster dimensions %dx%d exceed %dx%d", cfg.Width, cfg.Height, MaxPosterWidth, MaxPosterHeight)
	}
	return cfg.Width, cfg.Height, nil
}
