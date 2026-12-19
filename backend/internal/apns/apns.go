// Package apns sends iOS push notifications to the Apple Push Notification service over HTTP/2 using ES256 provider tokens.
package apns

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	// ProductionURL is the APNs HTTP/2 host for TestFlight and App Store builds.
	ProductionURL = "https://api.push.apple.com"
	// SandboxURL is the APNs HTTP/2 host for Xcode development builds.
	SandboxURL = "https://api.sandbox.push.apple.com"

	// providerTokenTTL refreshes the signed ES256 JWT before Apple's 60-minute expiry window.
	providerTokenTTL = 45 * time.Minute
	maxErrorBody     = 4096
)

// ErrUnregistered reports that APNs returned HTTP 410 because the device token is no longer active for the topic.
var ErrUnregistered = errors.New("apns device token unregistered")

// Config configures an APNs HTTP/2 client.
type Config struct {
	KeyID         string
	TeamID        string
	Topic         string
	PrivateKey    *ecdsa.PrivateKey
	PrivateKeyPEM []byte
	HTTPClient    *http.Client
	ProductionURL string
	SandboxURL    string
	Now           func() time.Time
}

// Event identifies a race notification lifecycle event sent to iOS clients.
type Event string

const (
	EventStarted   Event = "started"
	EventJoined    Event = "joined"
	EventFinished  Event = "finished"
	EventCancelled Event = "cancelled"
)

// Notification is one alert push to deliver to a single iOS device token.
type Notification struct {
	Token   string
	Sandbox bool
	Title   string
	Body    string
	RaceID  string
	Event   Event
}

type apsPayload struct {
	APS    apsBody `json:"aps"`
	RaceID string  `json:"raceId,omitempty"`
	Event  Event   `json:"event,omitempty"`
}

type apsBody struct {
	Alert apsAlert `json:"alert"`
	Sound string   `json:"sound"`
}

type apsAlert struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// Client sends notifications to APNs and caches the ES256 provider token.
type Client struct {
	key        *ecdsa.PrivateKey
	keyID      string
	teamID     string
	topic      string
	httpClient *http.Client
	prodURL    string
	sandboxURL string
	now        func() time.Time

	mu        sync.Mutex
	cachedJWT string
	issuedAt  time.Time
}

// ParsePrivateKey parses a PKCS#8 PEM (.p8) ECDSA P-256 private key from Apple Developer.
func ParsePrivateKey(pemBytes []byte) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("apns private key is not valid PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse apns private key: %w", err)
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, errors.New("apns private key must be an ECDSA P-256 key")
	}
	return key, nil
}

// New validates cfg and returns an APNs Client.
func New(cfg Config) (*Client, error) {
	if cfg.KeyID == "" {
		return nil, errors.New("apns key ID is required")
	}
	if cfg.TeamID == "" {
		return nil, errors.New("apns team ID is required")
	}
	if cfg.Topic == "" {
		return nil, errors.New("apns topic is required")
	}
	key := cfg.PrivateKey
	if key == nil {
		if len(cfg.PrivateKeyPEM) == 0 {
			return nil, errors.New("apns private key is required")
		}
		var err error
		key, err = ParsePrivateKey(cfg.PrivateKeyPEM)
		if err != nil {
			return nil, err
		}
	} else if key.Curve != elliptic.P256() {
		return nil, errors.New("apns private key must be an ECDSA P-256 key")
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.ForceAttemptHTTP2 = true
		httpClient = &http.Client{Transport: transport}
	}
	prodURL := cmp.Or(strings.TrimRight(cfg.ProductionURL, "/"), ProductionURL)
	sandboxURL := cmp.Or(strings.TrimRight(cfg.SandboxURL, "/"), SandboxURL)
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Client{
		key:        key,
		keyID:      cfg.KeyID,
		teamID:     cfg.TeamID,
		topic:      cfg.Topic,
		httpClient: httpClient,
		prodURL:    prodURL,
		sandboxURL: sandboxURL,
		now:        now,
	}, nil
}

// Send delivers n to APNs. It returns ErrUnregistered when APNs answers HTTP 410.
func (c *Client) Send(ctx context.Context, n Notification) error {
	jwt, err := c.providerToken()
	if err != nil {
		return err
	}
	body, err := json.Marshal(apsPayload{
		APS: apsBody{
			Alert: apsAlert{Title: n.Title, Body: n.Body},
			Sound: "default",
		},
		RaceID: n.RaceID,
		Event:  n.Event,
	})
	if err != nil {
		return err
	}
	baseURL := c.prodURL
	if n.Sandbox {
		baseURL = c.sandboxURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/3/device/"+n.Token, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("authorization", "bearer "+jwt)
	req.Header.Set("apns-topic", c.topic)
	req.Header.Set("apns-push-type", "alert")
	req.Header.Set("apns-priority", "10")
	req.Header.Set("content-type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	if resp.StatusCode == http.StatusGone {
		return ErrUnregistered
	}
	var apnsErr struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(raw, &apnsErr)
	if resp.StatusCode == http.StatusForbidden && apnsErr.Reason == "ExpiredProviderToken" {
		c.invalidateToken(jwt)
	}
	if apnsErr.Reason != "" {
		return fmt.Errorf("apns status %d: %s", resp.StatusCode, apnsErr.Reason)
	}
	return fmt.Errorf("apns status %d", resp.StatusCode)
}

func (c *Client) invalidateToken(expired string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cachedJWT == expired {
		c.cachedJWT = ""
		c.issuedAt = time.Time{}
	}
}

func (c *Client) providerToken() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now().UTC()
	if c.cachedJWT != "" && now.Sub(c.issuedAt) < providerTokenTTL {
		return c.cachedJWT, nil
	}
	header, err := json.Marshal(struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}{Alg: "ES256", Kid: c.keyID})
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(struct {
		Iss string `json:"iss"`
		Iat int64  `json:"iat"`
	}{Iss: c.teamID, Iat: now.Unix()})
	if err != nil {
		return "", err
	}
	signingInput := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, c.key, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign apns token: %w", err)
	}
	var sig [64]byte
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	jwt := signingInput + "." + base64.RawURLEncoding.EncodeToString(sig[:])
	c.cachedJWT = jwt
	c.issuedAt = now
	return jwt, nil
}
