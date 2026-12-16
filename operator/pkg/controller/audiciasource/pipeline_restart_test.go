package audiciasource

import (
	"context"
	"fmt"
	"testing"
	"time"

	authnv1 "k8s.io/api/authentication/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	auditv1 "k8s.io/apiserver/pkg/apis/audit/v1"
	ctrl "sigs.k8s.io/controller-runtime"

	audiciav1alpha1 "github.com/felixnotka/audicia/operator/pkg/apis/audicia.io/v1alpha1"
	"github.com/felixnotka/audicia/operator/pkg/filter"
	"github.com/felixnotka/audicia/operator/pkg/strategy"
)

func waitForReadyReason(t *testing.T, r *Reconciler, key types.NamespacedName, reason string) *metav1.Condition {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var src audiciav1alpha1.AudiciaSource
		if err := r.Get(context.Background(), key, &src); err != nil {
			t.Fatalf("get source: %v", err)
		}
		c := meta.FindStatusCondition(src.Status.Conditions, "Ready")
		if c != nil && c.Reason == reason {
			return c
		}
		if time.Now().After(deadline) {
			t.Fatalf("Ready condition never got reason %q, last: %+v", reason, c)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// waitForStopped waits until the pipeline has marked itself as stopped and
// returns its failure count.
func waitForStopped(t *testing.T, r *Reconciler, ps *pipelineState) int {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		stopped, failures := ps.stopped, ps.failures
		r.mu.Unlock()
		if stopped {
			return failures
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("pipeline never stopped")
	return 0
}

// A pipeline that ends on its own used to leave its entry behind: Ready
// stayed as it was and no reconcile ever started it again, until the
// operator restarted.
func TestReconcile_StoppedPipelineReportsAndRestarts(t *testing.T) {
	// A file source without a location cannot start.
	source := &audiciav1alpha1.AudiciaSource{
		ObjectMeta: metav1.ObjectMeta{Name: "broken", Namespace: "default", Generation: 1},
		Spec:       audiciav1alpha1.AudiciaSourceSpec{SourceType: audiciav1alpha1.SourceTypeK8sAuditLog},
	}
	r := newTestReconciler(source)
	key := types.NamespacedName{Name: "broken", Namespace: "default"}
	req := ctrl.Request{NamespacedName: key}

	if _, err := r.Reconcile(context.Background(), req); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	cond := waitForReadyReason(t, r, key, "SourceInvalid")
	if cond.Status != metav1.ConditionFalse {
		t.Errorf("Ready = %s, want False", cond.Status)
	}

	// Before the delay has passed, the next reconcile only schedules the
	// restart.
	r.mu.Lock()
	first := r.pipelines[key]
	r.mu.Unlock()
	res, err := r.Reconcile(context.Background(), req)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if res.RequeueAfter <= 0 || res.RequeueAfter > pipelineRetryMin {
		t.Errorf("RequeueAfter = %s, want (0, %s]", res.RequeueAfter, pipelineRetryMin)
	}
	r.mu.Lock()
	same := r.pipelines[key] == first
	r.mu.Unlock()
	if !same {
		t.Error("pipeline restarted before its delay passed")
	}

	// After the delay it starts again, and a second failure waits longer.
	r.mu.Lock()
	first.retryAt = time.Now().Add(-time.Second)
	r.mu.Unlock()
	if _, err := r.Reconcile(context.Background(), req); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	r.mu.Lock()
	second := r.pipelines[key]
	r.mu.Unlock()
	if second == first {
		t.Fatal("pipeline was not started again after its delay")
	}
	if failures := waitForStopped(t, r, second); failures != 2 {
		t.Errorf("failures = %d, want 2", failures)
	}
	res, _ = r.Reconcile(context.Background(), req)
	if res.RequeueAfter <= pipelineRetryMin {
		t.Errorf("RequeueAfter after the second failure = %s, want more than %s", res.RequeueAfter, pipelineRetryMin)
	}
}

// A pipeline stopped on purpose – spec change, source deleted – is not a
// failure.
func TestPipelineStopped_CancelledIsNotReported(t *testing.T) {
	source := &audiciav1alpha1.AudiciaSource{ObjectMeta: metav1.ObjectMeta{Name: "src", Namespace: "default"}}
	r := newTestReconciler(source)
	key := types.NamespacedName{Name: "src", Namespace: "default"}
	ctx, cancel := context.WithCancel(context.Background())
	ps := &pipelineState{cancel: cancel, startedAt: time.Now()}
	r.pipelines[key] = ps
	cancel()

	r.pipelineStopped(ctx, key, *source, ps, "IngestorStopped", "stopped")

	if ps.stopped {
		t.Error("a cancelled pipeline was marked as stopped")
	}
	var src audiciav1alpha1.AudiciaSource
	_ = r.Get(context.Background(), key, &src)
	if c := meta.FindStatusCondition(src.Status.Conditions, "Ready"); c != nil {
		t.Errorf("Ready condition set for a cancelled pipeline: %+v", c)
	}
}

func TestPipelineRetryDelay(t *testing.T) {
	for failures, want := range map[int]time.Duration{
		1: 10 * time.Second, 2: 20 * time.Second, 3: 40 * time.Second,
		6: 5 * time.Minute, 50: 5 * time.Minute,
	} {
		if got := pipelineRetryDelay(failures); got != want {
			t.Errorf("pipelineRetryDelay(%d) = %s, want %s", failures, got, want)
		}
	}
}

// Events gathered since the last flush were lost when the ingestor closed
// its channel: only a cancelled context flushed.
func TestEventLoop_ChannelClosedFlushesPending(t *testing.T) {
	source := audiciav1alpha1.AudiciaSource{
		ObjectMeta: metav1.ObjectMeta{Name: "src", Namespace: "default"},
		Spec:       audiciav1alpha1.AudiciaSourceSpec{Checkpoint: audiciav1alpha1.CheckpointConfig{IntervalSeconds: 3600}},
	}
	r := newTestReconciler(&source)
	key := types.NamespacedName{Name: "src", Namespace: "default"}
	filterChain, _ := filter.NewChain(nil)

	events := make(chan auditv1.Event, 1)
	events <- auditv1.Event{
		Verb:      "get",
		User:      authnv1.UserInfo{Username: "system:serviceaccount:default:closing-sa"},
		ObjectRef: &auditv1.ObjectReference{Resource: "pods", Namespace: "default"},
	}
	close(events)

	r.eventLoop(context.Background(), key, source, strategy.NewEngine(audiciav1alpha1.PolicyStrategy{}), filterChain, &fakeIngestor{}, events)

	var report audiciav1alpha1.AudiciaReport
	name := fmt.Sprintf("report-%s", sanitizeName("closing-sa"))
	if err := r.Get(context.Background(), types.NamespacedName{Name: name, Namespace: "default"}, &report); err != nil {
		t.Errorf("events before the channel closed were not flushed: %v", err)
	}
}
