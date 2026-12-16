package ingestor

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	auditv1 "k8s.io/apiserver/pkg/apis/audit/v1"
)

func TestHandleAuditRequest_ValidPost(t *testing.T) {
	w := &WebhookIngestor{MaxRequestBodyBytes: 1048576}
	ch := make(chan auditv1.Event, 10)
	dedup := newDeduplicationCache(100)
	limiter := newRateLimiter(100)

	handler := w.handleAuditRequest(ch, dedup, limiter)

	eventList := auditv1.EventList{
		TypeMeta: metav1.TypeMeta{Kind: "EventList", APIVersion: "audit.k8s.io/v1"},
		Items: []auditv1.Event{
			{
				TypeMeta: metav1.TypeMeta{Kind: "Event", APIVersion: "audit.k8s.io/v1"},
				Level:    "Metadata",
				AuditID:  "test-1",
				Verb:     "get",
			},
			{
				TypeMeta: metav1.TypeMeta{Kind: "Event", APIVersion: "audit.k8s.io/v1"},
				Level:    "Metadata",
				AuditID:  "test-2",
				Verb:     "list",
			},
		},
	}
	body, _ := json.Marshal(eventList)

	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	rr := httptest.NewRecorder()

	handler(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rr.Code, http.StatusOK)
	}

	close(ch)
	var count int
	for range ch {
		count++
	}
	if count != 2 {
		t.Errorf("got %d events, want 2", count)
	}
}

func TestHandleAuditRequest_GetMethodRejected(t *testing.T) {
	w := &WebhookIngestor{MaxRequestBodyBytes: 1048576}
	ch := make(chan auditv1.Event, 10)
	dedup := newDeduplicationCache(100)
	limiter := newRateLimiter(100)

	handler := w.handleAuditRequest(ch, dedup, limiter)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()

	handler(rr, req)

	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want %d", rr.Code, http.StatusMethodNotAllowed)
	}
}

func TestHandleAuditRequest_InvalidJSON(t *testing.T) {
	w := &WebhookIngestor{MaxRequestBodyBytes: 1048576}
	ch := make(chan auditv1.Event, 10)
	dedup := newDeduplicationCache(100)
	limiter := newRateLimiter(100)

	handler := w.handleAuditRequest(ch, dedup, limiter)

	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader([]byte("not json")))
	rr := httptest.NewRecorder()

	handler(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rr.Code, http.StatusBadRequest)
	}
}

func TestHandleAuditRequest_Deduplication(t *testing.T) {
	w := &WebhookIngestor{MaxRequestBodyBytes: 1048576}
	ch := make(chan auditv1.Event, 10)
	dedup := newDeduplicationCache(100)
	limiter := newRateLimiter(100)

	handler := w.handleAuditRequest(ch, dedup, limiter)

	// Send same auditID twice.
	eventList := auditv1.EventList{
		Items: []auditv1.Event{
			{AuditID: "dup-1", Verb: "get"},
			{AuditID: "dup-1", Verb: "get"},
			{AuditID: "dup-2", Verb: "list"},
		},
	}
	body, _ := json.Marshal(eventList)

	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	rr := httptest.NewRecorder()

	handler(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rr.Code, http.StatusOK)
	}

	close(ch)
	var count int
	for range ch {
		count++
	}
	// dup-1 should only be sent once, dup-2 once = 2 total.
	if count != 2 {
		t.Errorf("got %d events, want 2 (deduplication)", count)
	}
}

func TestDeduplicationCache_Basic(t *testing.T) {
	c := newDeduplicationCache(3)

	if c.seen("a") {
		t.Error("'a' should not be seen yet")
	}
	if !c.seen("a") {
		t.Error("'a' should be seen now")
	}
}

func TestDeduplicationCache_Eviction(t *testing.T) {
	c := newDeduplicationCache(2)

	c.seen("a")
	c.seen("b")
	c.seen("c") // Should evict "a". Cache: ["b","c"].

	// Check "b" first — it should still be present.
	// (Note: seen() is check-and-add, so checking "a" first would re-add it
	// and evict "b", making the second assertion fail.)
	if !c.seen("b") {
		t.Error("'b' should still be present")
	}
	if c.seen("a") {
		t.Error("'a' should have been evicted")
	}
}

func TestRateLimiter_AllowsWithinLimit(t *testing.T) {
	rl := newRateLimiter(10)
	for i := 0; i < 10; i++ {
		if !rl.allow() {
			t.Errorf("request %d should be allowed", i)
		}
	}
}

func TestRateLimiter_DeniesOverLimit(t *testing.T) {
	rl := newRateLimiter(1)
	rl.allow() // Consume the single token.
	if rl.allow() {
		t.Error("second request should be denied")
	}
}

func TestHandleAuditRequest_BodyTooLarge(t *testing.T) {
	w := &WebhookIngestor{MaxRequestBodyBytes: 10} // Tiny limit.
	ch := make(chan auditv1.Event, 10)
	dedup := newDeduplicationCache(100)
	limiter := newRateLimiter(100)

	handler := w.handleAuditRequest(ch, dedup, limiter)

	// Build a body larger than 10 bytes.
	body := bytes.Repeat([]byte("x"), 100)
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	rr := httptest.NewRecorder()

	handler(rr, req)

	if rr.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, want %d", rr.Code, http.StatusRequestEntityTooLarge)
	}
}

func TestHandleAuditRequest_RateLimited(t *testing.T) {
	w := &WebhookIngestor{MaxRequestBodyBytes: 1048576}
	ch := make(chan auditv1.Event, 10)
	dedup := newDeduplicationCache(100)
	limiter := newRateLimiter(1) // Allow only 1 request per second.

	handler := w.handleAuditRequest(ch, dedup, limiter)

	eventList := auditv1.EventList{
		Items: []auditv1.Event{{AuditID: "rl-1", Verb: "get"}},
	}
	body, _ := json.Marshal(eventList)

	// First request should succeed.
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	handler(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("first request: status = %d, want %d", rr.Code, http.StatusOK)
	}

	// Second request should be rate limited.
	req = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	rr = httptest.NewRecorder()
	handler(rr, req)
	if rr.Code != http.StatusTooManyRequests {
		t.Errorf("second request: status = %d, want %d", rr.Code, http.StatusTooManyRequests)
	}
}

func TestHandleAuditRequest_ChannelFull(t *testing.T) {
	w := &WebhookIngestor{MaxRequestBodyBytes: 1048576}
	ch := make(chan auditv1.Event, 1) // Only room for 1 event.
	dedup := newDeduplicationCache(100)
	limiter := newRateLimiter(100)

	handler := w.handleAuditRequest(ch, dedup, limiter)

	// Send 3 events — channel can only hold 1, so eventually the handler
	// should return 429 when it cannot send.
	eventList := auditv1.EventList{
		Items: []auditv1.Event{
			{AuditID: "cf-1", Verb: "get"},
			{AuditID: "cf-2", Verb: "list"},
			{AuditID: "cf-3", Verb: "create"},
		},
	}
	body, _ := json.Marshal(eventList)

	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	handler(rr, req)

	if rr.Code != http.StatusTooManyRequests {
		t.Errorf("status = %d, want %d (channel full)", rr.Code, http.StatusTooManyRequests)
	}
}

func TestHandleAuditRequest_EmptyAuditID(t *testing.T) {
	w := &WebhookIngestor{MaxRequestBodyBytes: 1048576}
	ch := make(chan auditv1.Event, 10)
	dedup := newDeduplicationCache(100)
	limiter := newRateLimiter(100)

	handler := w.handleAuditRequest(ch, dedup, limiter)

	// Events with empty AuditID should bypass deduplication.
	eventList := auditv1.EventList{
		Items: []auditv1.Event{
			{AuditID: "", Verb: "get"},
			{AuditID: "", Verb: "list"},
		},
	}
	body, _ := json.Marshal(eventList)

	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	handler(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rr.Code, http.StatusOK)
	}

	close(ch)
	var count int
	for range ch {
		count++
	}
	if count != 2 {
		t.Errorf("got %d events, want 2 (empty AuditID bypasses dedup)", count)
	}
}

func TestWebhookIngestor_Checkpoint(t *testing.T) {
	w := NewWebhookIngestor(8443, "", "")
	pos := w.Checkpoint()
	if pos.FileOffset != 0 || pos.Inode != 0 || pos.LastTimestamp != "" {
		t.Errorf("webhook checkpoint should be empty, got %+v", pos)
	}
}

// --- buildMTLSConfig ---

func TestBuildMTLSConfig(t *testing.T) {
	certPEM := generateTestCACert(t)

	tmpFile := writeTempFile(t, certPEM)

	w := &WebhookIngestor{ClientCAFile: tmpFile}
	tlsConfig, err := w.buildMTLSConfig()
	if err != nil {
		t.Fatalf("buildMTLSConfig: %v", err)
	}

	if tlsConfig.ClientAuth != tls.RequireAndVerifyClientCert {
		t.Errorf("ClientAuth = %v, want RequireAndVerifyClientCert", tlsConfig.ClientAuth)
	}
	if tlsConfig.ClientCAs == nil {
		t.Error("expected non-nil ClientCAs pool")
	}
	if tlsConfig.MinVersion != tls.VersionTLS12 {
		t.Errorf("MinVersion = %d, want TLS 1.2 (%d)", tlsConfig.MinVersion, tls.VersionTLS12)
	}
}

func TestBuildMTLSConfig_FileNotFound(t *testing.T) {
	w := &WebhookIngestor{ClientCAFile: "/nonexistent/path/ca.pem"}
	_, err := w.buildMTLSConfig()
	if err == nil {
		t.Error("expected error for nonexistent CA file")
	}
}

func TestBuildMTLSConfig_InvalidPEM(t *testing.T) {
	tmpFile := writeTempFile(t, []byte("not a valid PEM certificate"))

	w := &WebhookIngestor{ClientCAFile: tmpFile}
	_, err := w.buildMTLSConfig()
	if err == nil {
		t.Error("expected error for invalid PEM data")
	}
}

func generateTestCACert(t *testing.T) []byte {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-ca"},
		NotBefore:             time.Now().Add(-1 * time.Hour),
		NotAfter:              time.Now().Add(1 * time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
	}

	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}

	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
}

func writeTempFile(t *testing.T, data []byte) string {
	t.Helper()
	f, err := os.CreateTemp("", "test-ca-*.pem")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(f.Name()) })
	if _, err := f.Write(data); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	return f.Name()
}

// A server that cannot start must end runServer and close the event channel
// without waiting for the context, so the pipeline sees the ingestor stop.
func TestRunServer_StartFailureClosesChannel(t *testing.T) {
	w := &WebhookIngestor{TLSCertFile: "/nonexistent/tls.crt", TLSKeyFile: "/nonexistent/tls.key"}
	server := &http.Server{Addr: "127.0.0.1:0", ReadHeaderTimeout: time.Second}
	ch := make(chan auditv1.Event)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan struct{})
	go func() {
		w.runServer(ctx, server, ch)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("runServer did not return after the server failed to start")
	}
	if _, open := <-ch; open {
		t.Fatal("event channel still open after runServer returned")
	}
}
