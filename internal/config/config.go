// Package config reads the environment: secrets, addresses and paths. Everything else is in board.Settings.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"
)

const minSecret = 32

type Config struct {
	Addr                string
	DatabaseURL         string
	DataDir             string
	SiteName            string
	BaseURL             *url.URL
	Secret              string
	ClientIPHeader      string
	TrustedProxies      []netip.Prefix
	Location            *time.Location
	TelegramToken       string
	TelegramAPI         string
	PreviewUserAgent    string
	YouTubeKey          string
	SpotifyClientID     string
	SpotifyClientSecret string
	SpotifyRefreshToken string
}

// Origin is the public address without a trailing slash.
func (c Config) Origin() string { return c.BaseURL.Scheme + "://" + c.BaseURL.Host }

// Load reports every wrong variable at once.
func Load() (Config, error) {
	var errs []error
	check := func(name string, err error) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
	}
	c := Config{
		Addr:                env("ADDR", ":8080"),
		DatabaseURL:         os.Getenv("DATABASE_URL"),
		DataDir:             env("DATA_DIR", "data"),
		SiteName:            env("SITE_NAME", "pabochan"),
		Secret:              os.Getenv("SECRET"),
		ClientIPHeader:      env("CLIENT_IP_HEADER", "X-Forwarded-For"),
		TelegramToken:       os.Getenv("TELEGRAM_BOT_TOKEN"),
		TelegramAPI:         strings.TrimSuffix(env("TELEGRAM_API_URL", "https://api.telegram.org"), "/"),
		PreviewUserAgent:    os.Getenv("PREVIEW_USER_AGENT"),
		YouTubeKey:          os.Getenv("YOUTUBE_API_KEY"),
		SpotifyClientID:     os.Getenv("SPOTIFY_CLIENT_ID"),
		SpotifyClientSecret: os.Getenv("SPOTIFY_CLIENT_SECRET"),
		SpotifyRefreshToken: os.Getenv("SPOTIFY_REFRESH_TOKEN"),
	}
	if c.DatabaseURL == "" {
		check("DATABASE_URL", errors.New("must be set"))
	}
	if len(c.Secret) < minSecret {
		check("SECRET", fmt.Errorf("must have at least %d characters", minSecret))
	}
	var err error
	c.BaseURL, err = url.Parse(env("BASE_URL", "http://localhost:8080"))
	if err == nil && (c.BaseURL.Host == "" || (c.BaseURL.Scheme != "http" && c.BaseURL.Scheme != "https")) {
		err = errors.New("must be a full http or https url")
	}
	check("BASE_URL", err)
	c.TrustedProxies, err = prefixes(os.Getenv("TRUSTED_PROXIES"))
	check("TRUSTED_PROXIES", err)
	c.Location, err = time.LoadLocation(env("TIMEZONE", "Europe/Moscow"))
	check("TIMEZONE", err)
	return c, errors.Join(errs...)
}

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func prefixes(list string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for part := range strings.SplitSeq(list, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		p, err := netip.ParsePrefix(part)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}
