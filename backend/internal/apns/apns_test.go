package apns

import (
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
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testKeyPEM(t *testing.T) (*ecdsa.PrivateKey, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func verifyES256(t *testing.T, pub *ecdsa.PublicKey, jwt string) (header map[string]any, claims map[string]any) {
	t.Helper()
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		t.Fatalf("jwt has %d parts, want 3", len(parts))
	}
	hBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode header: %v", err)
	}
	cBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode claims: %v", err)
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatalf("decode sig: %v", err)
	}
	if len(sigBytes) != 64 {
		t.Fatalf("sig len = %d, want 64", len(sigBytes))
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r := new(big.Int).SetBytes(sigBytes[:32])
	s := new(big.Int).SetBytes(sigBytes[32:])
	if !ecdsa.Verify(pub, digest[:], r, s) {
		t.Fatal("ES256 signature verification failed")
	}
	if err := json.Unmarshal(hBytes, &header); err != nil {
		t.Fatalf("unmarshal header: %v", err)
	}
	if err := json.Unmarshal(cBytes, &claims); err != nil {
		t.Fatalf("unmarshal claims: %v", err)
	}
	return header, claims
}

func TestSendSignsES256AndRoutesEnvironment(t *testing.T) {
	key, pemBytes := testKeyPEM(t)
	now := time.Date(2026, 11, 29, 17, 0, 0, 0, time.UTC)

	var gotProdPath, gotProdAuth, gotProdTopic, gotProdPushType, gotProdPriority string
	var gotProdBody []byte
	prod := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotProdPath = r.URL.Path
		gotProdAuth = r.Header.Get("authorization")
		gotProdTopic = r.Header.Get("apns-topic")
		gotProdPushType = r.Header.Get("apns-push-type")
		gotProdPriority = r.Header.Get("apns-priority")
		gotProdBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer prod.Close()

	var sandboxHits atomic.Int32
	sandbox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sandboxHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer sandbox.Close()

	client, err := New(Config{
		KeyID:         "KEY1234567",
		TeamID:        "TEAM123456",
		Topic:         "me.rustatian.slowo",
		PrivateKeyPEM: pemBytes,
		HTTPClient:    prod.Client(),
		ProductionURL: prod.URL,
		SandboxURL:    sandbox.URL,
		Now:           func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	token := strings.Repeat("ab", 32)
	if err := client.Send(context.Background(), Notification{
		Token:  token,
		Title:  "Nowe zawody",
		Body:   "Ola rozpoczyna zawody do 10 pkt. Dołącz!",
		RaceID: "race-1",
		Event:  "started",
	}); err != nil {
		t.Fatalf("Send prod: %v", err)
	}

	if gotProdPath != "/3/device/"+token {
		t.Errorf("path = %q, want /3/device/%s", gotProdPath, token)
	}
	if gotProdTopic != "me.rustatian.slowo" || gotProdPushType != "alert" || gotProdPriority != "10" {
		t.Errorf("headers = topic:%q type:%q priority:%q", gotProdTopic, gotProdPushType, gotProdPriority)
	}
	jwt, ok := strings.CutPrefix(gotProdAuth, "bearer ")
	if !ok {
		t.Fatalf("auth = %q, want bearer prefix", gotProdAuth)
	}
	header, claims := verifyES256(t, &key.PublicKey, jwt)
	if header["alg"] != "ES256" || header["kid"] != "KEY1234567" {
		t.Errorf("header = %v", header)
	}
	if claims["iss"] != "TEAM123456" || int64(claims["iat"].(float64)) != now.Unix() {
		t.Errorf("claims = %v", claims)
	}
	var payload map[string]any
	if err := json.Unmarshal(gotProdBody, &payload); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if payload["raceId"] != "race-1" || payload["event"] != "started" {
		t.Errorf("payload = %v", payload)
	}

	// Second call within TTL reuses the cached JWT and routes sandbox notifications to the sandbox URL.
	if err := client.Send(context.Background(), Notification{
		Token:   token,
		Sandbox: true,
		Title:   "Zawody",
		Body:    "Adam dołącza do zawodów.",
	}); err != nil {
		t.Fatalf("Send sandbox: %v", err)
	}
	if sandboxHits.Load() != 1 {
		t.Errorf("sandbox hits = %d, want 1", sandboxHits.Load())
	}
	cachedJWT, err := client.providerToken()
	if err != nil || cachedJWT != jwt {
		t.Errorf("expected cached JWT reuse")
	}

	// Advancing past TTL signs a fresh JWT.
	now = now.Add(46 * time.Minute)
	refreshedJWT, err := client.providerToken()
	if err != nil || refreshedJWT == jwt {
		t.Errorf("expected refreshed JWT after TTL")
	}
	_, newClaims := verifyES256(t, &key.PublicKey, refreshedJWT)
	if int64(newClaims["iat"].(float64)) != now.Unix() {
		t.Errorf("refreshed iat = %v, want %d", newClaims["iat"], now.Unix())
	}
}

func TestSendHandles410AndExpiredToken(t *testing.T) {
	_, pemBytes := testKeyPEM(t)
	var status atomic.Int32
	var reason atomic.Value
	reason.Store("Unregistered")
	status.Store(http.StatusGone)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte(`{"reason":"` + reason.Load().(string) + `"}`))
	}))
	defer srv.Close()

	client, err := New(Config{
		KeyID:         "KEY1234567",
		TeamID:        "TEAM123456",
		Topic:         "me.rustatian.slowo",
		PrivateKeyPEM: pemBytes,
		HTTPClient:    srv.Client(),
		ProductionURL: srv.URL,
	})
	if err != nil {
		t.Fatal(err)
	}

	err = client.Send(context.Background(), Notification{Token: strings.Repeat("cd", 32), Title: "t", Body: "b"})
	if !errors.Is(err, ErrUnregistered) {
		t.Fatalf("410 err = %v, want ErrUnregistered", err)
	}

	firstJWT, _ := client.providerToken()
	status.Store(http.StatusForbidden)
	reason.Store("ExpiredProviderToken")
	err = client.Send(context.Background(), Notification{Token: strings.Repeat("cd", 32), Title: "t", Body: "b"})
	if err == nil || !strings.Contains(err.Error(), "ExpiredProviderToken") {
		t.Fatalf("403 err = %v, want ExpiredProviderToken", err)
	}
	secondJWT, _ := client.providerToken()
	if secondJWT == firstJWT {
		t.Fatal("expected cached JWT to be invalidated on ExpiredProviderToken")
	}
}

func TestParsePrivateKeyRejectsInvalidInput(t *testing.T) {
	if _, err := ParsePrivateKey([]byte("not pem")); err == nil {
		t.Fatal("expected error for non-PEM input")
	}
	// P-384 key must be rejected because APNs requires ES256 (P-256).
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(p384)
	if _, err := ParsePrivateKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})); err == nil {
		t.Fatal("expected error for P-384 key")
	}
}
