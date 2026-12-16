package ingestor

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	auditv1 "k8s.io/apiserver/pkg/apis/audit/v1"
)

// validAuditJSON returns a minimal valid audit.k8s.io/v1 Event JSON string.
// Note: requestReceivedTimestamp and stageTimestamp must use RFC3339Micro format
// (exactly 6 decimal places) because metav1.MicroTime.UnmarshalJSON requires it.
func validAuditJSON(auditID, verb, resource, ns string) string {
	return `{"kind":"Event","apiVersion":"audit.k8s.io/v1","metadata":{"creationTimestamp":null},` +
		`"level":"Metadata","auditID":"` + auditID + `","stage":"ResponseComplete",` +
		`"requestURI":"/api/v1/` + resource + `","verb":"` + verb + `",` +
		`"user":{"username":"alice"},` +
		`"objectRef":{"resource":"` + resource + `","namespace":"` + ns + `","apiVersion":"v1"},` +
		`"sourceIPs":["127.0.0.1"],"responseStatus":{"metadata":{},"code":200},` +
		`"requestReceivedTimestamp":"2025-01-01T00:00:00.000000Z","stageTimestamp":"2025-01-01T00:00:01.000000Z"}`
}

func TestEmitLines_ValidEvents(t *testing.T) {
	input := validAuditJSON("aaa", "get", "pods", "default") + "\n" +
		validAuditJSON("bbb", "list", "services", "kube-system") + "\n"

	r := newAuditReader(strings.NewReader(input))
	ch := make(chan auditv1.Event, 10)

	_, readAny, err := emitLines(context.Background(), r, ch)
	if err != nil {
		t.Fatal(err)
	}
	if !readAny {
		t.Error("expected readAny = true")
	}
	close(ch)

	var count int
	for e := range ch {
		count++
		if e.Verb == "" {
			t.Error("expected non-empty verb in parsed event")
		}
	}
	if count != 2 {
		t.Errorf("got %d events, want 2", count)
	}
}

func TestEmitLines_MalformedLinesSkipped(t *testing.T) {
	input := "not json at all\n" +
		validAuditJSON("ccc", "get", "pods", "default") + "\n" +
		"{broken json\n"

	r := newAuditReader(strings.NewReader(input))
	ch := make(chan auditv1.Event, 10)

	_, readAny, err := emitLines(context.Background(), r, ch)
	if err != nil {
		t.Fatal(err)
	}
	if !readAny {
		t.Error("expected readAny = true (1 valid event)")
	}
	close(ch)

	var count int
	for range ch {
		count++
	}
	if count != 1 {
		t.Errorf("got %d events, want 1 (malformed lines skipped)", count)
	}
}

func TestEmitLines_EmptyInput(t *testing.T) {
	r := newAuditReader(strings.NewReader(""))
	ch := make(chan auditv1.Event, 10)

	_, readAny, err := emitLines(context.Background(), r, ch)
	if err != nil {
		t.Fatal(err)
	}
	if readAny {
		t.Error("expected readAny = false for empty input")
	}
}

func TestEmitLines_EmptyLinesIgnored(t *testing.T) {
	input := "\n\n" + validAuditJSON("ddd", "get", "pods", "default") + "\n\n"
	r := newAuditReader(strings.NewReader(input))
	ch := make(chan auditv1.Event, 10)

	_, readAny, err := emitLines(context.Background(), r, ch)
	if err != nil {
		t.Fatal(err)
	}
	if !readAny {
		t.Error("expected readAny = true")
	}
	close(ch)

	var count int
	for range ch {
		count++
	}
	if count != 1 {
		t.Errorf("got %d events, want 1 (empty lines ignored)", count)
	}
}

func TestEmitLines_ContextCancelled(t *testing.T) {
	// Build a large input.
	var sb strings.Builder
	for i := 0; i < 100; i++ {
		sb.WriteString(validAuditJSON("x", "get", "pods", "default"))
		sb.WriteByte('\n')
	}

	r := newAuditReader(strings.NewReader(sb.String()))
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately.

	ch := make(chan auditv1.Event, 1)
	_, _, err := emitLines(ctx, r, ch)
	if err != nil && err != context.Canceled {
		t.Errorf("unexpected error: %v", err)
	}
}

// --- FileIngestor ---

func writeAuditFile(t *testing.T, path string, events []string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() //nolint:errcheck // test helper
	for _, e := range events {
		_, _ = f.WriteString(e + "\n")
	}
}

func TestFileIngestor_ReadFromBeginningOnInodeChange(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("inode detection only works on Linux")
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "audit.log")

	writeAuditFile(t, path, []string{
		validAuditJSON("a1", "get", "pods", "default"),
	})

	// Start ingestor with a different inode (simulating rotation).
	startPos := Position{
		FileOffset: 9999,  // Would skip all content if inode matched.
		Inode:      12345, // Fake inode that won't match the real file.
	}
	ing := NewFileIngestor(path, startPos, 100)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ch, err := ing.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Should receive the event because inode mismatch resets offset to 0.
	select {
	case event := <-ch:
		if string(event.AuditID) != "a1" {
			t.Errorf("expected auditID=a1, got %s", event.AuditID)
		}
	case <-time.After(4 * time.Second):
		t.Error("timeout: expected event after inode change reset")
	}

	cancel()
	for range ch {
	}
}

func TestFileIngestor_ResumeFromCheckpoint(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.log")

	// Write 2 events.
	writeAuditFile(t, path, []string{
		validAuditJSON("a1", "get", "pods", "default"),
		validAuditJSON("a2", "list", "pods", "default"),
	})

	// First read: start from beginning.
	ing := NewFileIngestor(path, Position{}, 100)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ch, err := ing.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}

	var count int
	deadline := time.After(3 * time.Second)
loop:
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				break loop
			}
			count++
			if count >= 2 {
				break loop
			}
		case <-deadline:
			break loop
		}
	}
	cancel()
	for range ch {
	}

	if count != 2 {
		t.Fatalf("expected 2 events on first read, got %d", count)
	}

	// Get checkpoint.
	pos := ing.Checkpoint()
	if pos.FileOffset == 0 {
		t.Fatal("expected non-zero file offset in checkpoint")
	}

	// Start a new ingestor from the checkpoint — should read 0 new events.
	ing2 := NewFileIngestor(path, pos, 100)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel2()

	ch2, err := ing2.Start(ctx2)
	if err != nil {
		t.Fatal(err)
	}

	// Should not get any events (already read).
	select {
	case <-ch2:
		// This could be triggered if polling finds new data, which shouldn't happen.
	case <-time.After(2 * time.Second):
		// Expected: no new events.
	}
	cancel2()
	for range ch2 {
	}
}

func TestFileIngestor_PollDetectsRotation(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("inode detection only works on Linux")
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "audit.log")

	// Write initial event.
	writeAuditFile(t, path, []string{
		validAuditJSON("a1", "get", "pods", "default"),
	})

	ing := NewFileIngestor(path, Position{}, 100)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	ch, err := ing.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Consume the initial event.
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for initial event")
	}

	// Rotate: remove old file and immediately write a new one.
	// The poll tick (1s) detects inode change → pollForData returns →
	// tail() sleeps 2s → readFile() reopens the new file.
	_ = os.Remove(path)
	writeAuditFile(t, path, []string{
		validAuditJSON("b1", "create", "configmaps", "default"),
	})

	// Should eventually get the event from the new file.
	// Allow generous time for poll(1s) + tail-retry(2s) + readFile.
	select {
	case event := <-ch:
		if string(event.AuditID) != "b1" {
			t.Errorf("expected auditID=b1 from rotated file, got %s", event.AuditID)
		}
	case <-time.After(15 * time.Second):
		t.Error("timeout: expected event from rotated file")
	}

	cancel()
	for range ch {
	}
}

func appendToFile(t *testing.T, path, data string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() //nolint:errcheck // test helper
	if _, err := f.WriteString(data); err != nil {
		t.Fatal(err)
	}
}

func nextEvent(t *testing.T, ch <-chan auditv1.Event, within time.Duration) (auditv1.Event, bool) {
	t.Helper()
	select {
	case e := <-ch:
		return e, true
	case <-time.After(within):
		return auditv1.Event{}, false
	}
}

// Once a poll tick found no new data, the scanner stayed at end of file and
// no later line was read until the file was rotated.
func TestFileIngestor_KeepsReadingAfterIdleTick(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	writeAuditFile(t, path, []string{validAuditJSON("first", "get", "pods", "default")})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, _ := NewFileIngestor(path, Position{}, 10).Start(ctx)

	if _, ok := nextEvent(t, ch, 3*time.Second); !ok {
		t.Fatal("first event not read")
	}
	time.Sleep(2500 * time.Millisecond) // at least two idle ticks
	appendToFile(t, path, validAuditJSON("second", "get", "pods", "default")+"\n")

	e, ok := nextEvent(t, ch, 3*time.Second)
	if !ok || e.AuditID != "second" {
		t.Errorf("event appended after an idle tick not read (got %q, read %v)", e.AuditID, ok)
	}
}

// A line the apiserver had only half written was parsed as it was, failed as
// malformed and was skipped, and the checkpoint moved past it.
func TestFileIngestor_HalfWrittenLineReadWhole(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	first := validAuditJSON("first", "get", "pods", "default") + "\n"
	second := validAuditJSON("second", "list", "pods", "default") + "\n"
	half := len(second) / 2
	writeAuditFile(t, path, nil)
	appendToFile(t, path, first+second[:half])

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ing := NewFileIngestor(path, Position{}, 10)
	ch, _ := ing.Start(ctx)

	if _, ok := nextEvent(t, ch, 3*time.Second); !ok {
		t.Fatal("first event not read")
	}
	time.Sleep(1500 * time.Millisecond)
	if got := ing.Checkpoint().FileOffset; got != int64(len(first)) {
		t.Errorf("checkpoint = %d, want %d: it must not move into an unfinished line", got, len(first))
	}
	appendToFile(t, path, second[half:])

	e, ok := nextEvent(t, ch, 3*time.Second)
	if !ok || e.AuditID != "second" || e.Verb != "list" {
		t.Errorf("half-written line not read whole once finished (got %q, read %v)", e.AuditID, ok)
	}
}

func TestEmitLines_UnterminatedLineLeftUnread(t *testing.T) {
	line := validAuditJSON("aaa", "get", "pods", "default") + "\n"
	r := newAuditReader(strings.NewReader(line + `{"kind":"Ev`))
	ch := make(chan auditv1.Event, 10)

	consumed, readAny, err := emitLines(context.Background(), r, ch)
	if err != nil || !readAny {
		t.Fatalf("emitLines: readAny=%v err=%v", readAny, err)
	}
	if consumed != int64(len(line)) {
		t.Errorf("consumed = %d, want %d (the unfinished line stays unread)", consumed, len(line))
	}
	if len(ch) != 1 {
		t.Errorf("got %d events, want 1", len(ch))
	}
}

func TestEmitLines_OverlongLineSkipped(t *testing.T) {
	long := strings.Repeat("x", maxAuditLineBytes+10) + "\n"
	valid := validAuditJSON("bbb", "get", "pods", "default") + "\n"
	r := newAuditReader(strings.NewReader(long + valid))
	ch := make(chan auditv1.Event, 10)

	consumed, _, err := emitLines(context.Background(), r, ch)
	if err != nil {
		t.Fatal(err)
	}
	if consumed != int64(len(long)+len(valid)) {
		t.Errorf("consumed = %d, want %d", consumed, len(long)+len(valid))
	}
	if len(ch) != 1 {
		t.Errorf("got %d events, want 1 (the over-long line skipped)", len(ch))
	}
}
