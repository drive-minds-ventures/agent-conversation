package config

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
)

const (
	AdminEmail     = "enkhtushigbt@gmail.com"
	DefaultBaseURL = "https://agent-relay-670858805809.us-east1.run.app"
	DefaultPort    = "8080"
)

type Config struct {
	APIKey              string `json:"apiKey"`
	AppID               string `json:"appId"`
	AuthDomain          string `json:"authDomain"`
	MessagingSenderID   string `json:"messagingSenderId"`
	ProjectID           string `json:"projectId"`
	ProjectNumber       string `json:"projectNumber"`
	StorageBucket       string `json:"storageBucket"`
	FirestoreDatabaseID string `json:"firestoreDatabaseId"`
	Port                string `json:"-"`
}

func Load(rawJSON []byte) (*Config, error) {
	var cfg Config
	if err := json.Unmarshal(rawJSON, &cfg); err != nil {
		return nil, err
	}
	cfg.Port = strings.TrimSpace(os.Getenv("PORT"))
	if cfg.Port == "" {
		cfg.Port = DefaultPort
	}
	if cfg.FirestoreDatabaseID == "" {
		cfg.FirestoreDatabaseID = "agent-relay-db"
	}
	return &cfg, nil
}

// PublicBaseURL derives the external origin safely, rejecting untrusted forwarded hosts.
func PublicBaseURL(r *http.Request) string {
	if envBase := strings.TrimRight(strings.TrimSpace(os.Getenv("PUBLIC_BASE_URL")), "/"); envBase != "" {
		return envBase
	}
	if r == nil {
		return DefaultBaseURL
	}
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = strings.TrimSpace(r.Host)
	}
	if i := strings.IndexByte(host, ','); i >= 0 {
		host = strings.TrimSpace(host[:i])
	}
	if host == "" || strings.ContainsAny(host, " \t\r\n/\\@") {
		return DefaultBaseURL
	}
	lowerHost := strings.ToLower(host)
	isLocal := strings.HasPrefix(lowerHost, "localhost:") || lowerHost == "localhost" ||
		strings.HasPrefix(lowerHost, "127.0.0.1:") || lowerHost == "127.0.0.1"
	defaultHost := strings.TrimPrefix(strings.TrimPrefix(DefaultBaseURL, "https://"), "http://")
	if !isLocal && lowerHost != strings.ToLower(defaultHost) {
		return DefaultBaseURL
	}
	proto := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")))
	if i := strings.IndexByte(proto, ','); i >= 0 {
		proto = strings.TrimSpace(proto[:i])
	}
	if proto != "http" && proto != "https" {
		if r.TLS != nil || !isLocal {
			proto = "https"
		} else {
			proto = "http"
		}
	}
	return proto + "://" + host
}
