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
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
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

func postEvents(handler http.HandlerFunc, ctx context.Context, ids ...string) int {
	list := auditv1.EventList{}
	for _, id := range ids {
		list.Items = append(list.Items, auditv1.Event{AuditID: types.UID(id), Verb: "get"})
	}
	body, _ := json.Marshal(list)
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body)).WithContext(ctx)
	rr := httptest.NewRecorder()
	handler(rr, req)
	return rr.Code
}

// A full channel used to refuse the batch at once with 429, after the events
// before it were already taken. The handler now waits for room.
func TestHandleAuditRequest_ChannelFullWaitsForRoom(t *testing.T) {
	w := &WebhookIngestor{MaxRequestBodyBytes: 1048576}
	ch := make(chan auditv1.Event, 1) // Only room for 1 event.
	handler := w.handleAuditRequest(ch, newDeduplicationCache(100), newRateLimiter(100))

	got := make(chan []string)
	go func() {
		var ids []string
		for len(ids) < 3 {
			time.Sleep(20 * time.Millisecond) // a slow pipeline
			ids = append(ids, string((<-ch).AuditID))
		}
		got <- ids
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if code := postEvents(handler, ctx, "cf-1", "cf-2", "cf-3"); code != http.StatusOK {
		t.Errorf("status = %d, want %d: a full channel must be waited for", code, http.StatusOK)
	}
	select {
	case ids := <-got:
		if fmt.Sprint(ids) != "[cf-1 cf-2 cf-3]" {
			t.Errorf("delivered %v, want [cf-1 cf-2 cf-3]", ids)
		}
	case <-time.After(5 * time.Second):
		t.Error("not all events of the batch reached the channel")
	}
}

// When the request ends before there is room, the batch is refused. The
// event that did not fit used to be marked as seen already, so the retry
// skipped it and it was lost.
func TestHandleAuditRequest_RefusedBatchRetryDeliversEachEventOnce(t *testing.T) {
	w := &WebhookIngestor{MaxRequestBodyBytes: 1048576}
	ch := make(chan auditv1.Event, 2)
	handler := w.handleAuditRequest(ch, newDeduplicationCache(100), newRateLimiter(100))

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if code := postEvents(handler, ctx, "a", "b", "c", "d"); code != http.StatusTooManyRequests {
		t.Fatalf("first attempt: status = %d, want %d", code, http.StatusTooManyRequests)
	}
	delivered := []string{string((<-ch).AuditID), string((<-ch).AuditID)}

	if code := postEvents(handler, context.Background(), "a", "b", "c", "d"); code != http.StatusOK {
		t.Fatalf("retry: status = %d, want %d", code, http.StatusOK)
	}
	close(ch)
	for e := range ch {
		delivered = append(delivered, string(e.AuditID))
	}
	if fmt.Sprint(delivered) != "[a b c d]" {
		t.Errorf("delivered %v, want [a b c d]", delivered)
	}
}

func TestDeduplicationCache_Forget(t *testing.T) {
	c := newDeduplicationCache(2)
	c.seen("a")
	c.seen("b")
	c.forget("a")
	if c.seen("a") {
		t.Error("a forgotten key still counts as seen")
	}
	// "a" was added again after "b"; the next new key evicts "b".
	c.seen("c")
	if !c.seen("a") {
		t.Error("eviction dropped the newest key instead of the oldest")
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
