package audiciasource

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/events"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/felixnotka/audicia/operator/pkg/aggregator"
	audiciav1alpha1 "github.com/felixnotka/audicia/operator/pkg/apis/audicia.io/v1alpha1"
	"github.com/felixnotka/audicia/operator/pkg/normalizer"
	"github.com/felixnotka/audicia/operator/pkg/strategy"
)

// writeCounter counts the writes a reconciler sends to the API server, per
// kind of write and object type.
type writeCounter struct {
	mu     sync.Mutex
	counts map[string]int
}

func (w *writeCounter) add(op string, obj client.Object) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.counts[fmt.Sprintf("%s %T", op, obj)]++
}

func (w *writeCounter) reset() map[string]int {
	w.mu.Lock()
	defer w.mu.Unlock()
	got := w.counts
	w.counts = map[string]int{}
	return got
}

func newCountingReconciler(objs ...client.Object) (*Reconciler, *writeCounter) {
	wc := &writeCounter{counts: map[string]int{}}
	s := newTestScheme()
	c := fake.NewClientBuilder().
		WithScheme(s).
		WithObjects(objs...).
		WithStatusSubresource(
			&audiciav1alpha1.AudiciaSource{},
			&audiciav1alpha1.AudiciaReport{},
			&audiciav1alpha1.AudiciaPolicy{},
		).
		WithInterceptorFuncs(interceptor.Funcs{
			Create: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				wc.add("create", obj)
				return cl.Create(ctx, obj, opts...)
			},
			Update: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
				wc.add("update", obj)
				return cl.Update(ctx, obj, opts...)
			},
			Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				wc.add("patch", obj)
				return cl.Patch(ctx, obj, patch, opts...)
			},
			SubResourceUpdate: func(ctx context.Context, cl client.Client, sub string, obj client.Object, opts ...client.SubResourceUpdateOption) error {
				wc.add("update/"+sub, obj)
				return cl.SubResource(sub).Update(ctx, obj, opts...)
			},
		}).
		Build()
	return &Reconciler{
		Client:    c,
		Scheme:    s,
		Recorder:  events.NewFakeRecorder(100),
		pipelines: make(map[types.NamespacedName]*pipelineState),
	}, wc
}

// A flush with nothing new must not write: before, every flush rewrote the
// status of every report and policy, which on a busy cluster is most of the
// operator's own API traffic.
func TestFlush_UnchangedRulesWriteNothing(t *testing.T) {
	source := audiciav1alpha1.AudiciaSource{ObjectMeta: metav1.ObjectMeta{Name: "src", Namespace: "default"}}
	r, wc := newCountingReconciler(&source)
	engine := strategy.NewEngine(audiciav1alpha1.PolicyStrategy{})
	subject := audiciav1alpha1.Subject{Kind: audiciav1alpha1.SubjectKindServiceAccount, Name: "sa", Namespace: "default"}
	// Sub-second time stamps: the API server keeps seconds only, so an
	// in-memory comparison would see a change that is not there.
	seen := time.Date(2026, 1, 2, 3, 4, 5, 678_000_000, time.UTC)
	rules := []audiciav1alpha1.ObservedRule{
		makeObservedRule("pods", "get", "default", seen),
		makeObservedRule("configmaps", "list", "default", seen.Add(-time.Minute)),
	}

	flush := func() {
		t.Helper()
		if err := r.flushReport(context.Background(), source, subject, rules, 7, nil, logr.Discard()); err != nil {
			t.Fatalf("flushReport: %v", err)
		}
		if err := r.flushPolicy(context.Background(), source, engine, subject, rules, logr.Discard()); err != nil {
			t.Fatalf("flushPolicy: %v", err)
		}
	}

	flush()
	if first := wc.reset(); len(first) == 0 {
		t.Fatal("the first flush wrote nothing; the report and policy must be created")
	}

	flush()
	if second := wc.reset(); len(second) != 0 {
		t.Errorf("second flush with the same rules wrote %v, want no writes", second)
	}
}

// New activity on an older rule moves it to the front when rules are ordered
// by lastSeen. The suggested policy must not change for that: it grants the
// same, so its manifests and its spec stay as they are.
func TestFlushReports_NewActivityKeepsPolicyManifests(t *testing.T) {
	source := audiciav1alpha1.AudiciaSource{ObjectMeta: metav1.ObjectMeta{Name: "src", Namespace: "default"}}
	r, wc := newCountingReconciler(&source)
	engine := strategy.NewEngine(audiciav1alpha1.PolicyStrategy{})
	key := types.NamespacedName{Name: "src", Namespace: "default"}

	subjectKey := "ServiceAccount/default/sa"
	subjects := map[string]audiciav1alpha1.Subject{
		subjectKey: {Kind: audiciav1alpha1.SubjectKindServiceAccount, Name: "sa", Namespace: "default"},
	}
	agg := aggregator.New()
	aggregators := map[string]*aggregator.Aggregator{subjectKey: agg}

	t0 := time.Now().Add(-time.Hour)
	pods := normalizer.CanonicalRule{Resource: "pods", Verb: "get", Namespace: "default"}
	configmaps := normalizer.CanonicalRule{Resource: "configmaps", Verb: "list", Namespace: "default"}
	agg.Add(pods, t0, false)
	agg.Add(configmaps, t0.Add(time.Minute), false)

	r.flushReports(context.Background(), key, source, engine, aggregators, subjects)
	policy := &audiciav1alpha1.AudiciaPolicy{}
	if err := r.Get(context.Background(), types.NamespacedName{Name: "policy-sa", Namespace: "default"}, policy); err != nil {
		t.Fatalf("get policy: %v", err)
	}
	before := append([]string(nil), policy.Spec.Manifests...)
	wc.reset()

	// The older rule is used again and becomes the most recent one.
	agg.Add(pods, t0.Add(2*time.Minute), false)
	r.flushReports(context.Background(), key, source, engine, aggregators, subjects)

	if err := r.Get(context.Background(), types.NamespacedName{Name: "policy-sa", Namespace: "default"}, policy); err != nil {
		t.Fatalf("get policy: %v", err)
	}
	if fmt.Sprint(policy.Spec.Manifests) != fmt.Sprint(before) {
		t.Errorf("manifests changed although the granted rules did not:\nbefore %v\nafter  %v", before, policy.Spec.Manifests)
	}
	writes := wc.reset()
	for op, n := range writes {
		if op == "update *v1alpha1.AudiciaPolicy" || op == "update/status *v1alpha1.AudiciaPolicy" {
			t.Errorf("policy written %d times (%s) although it did not change", n, op)
		}
	}
	if writes["update/status *v1alpha1.AudiciaReport"] != 1 {
		t.Errorf("report status writes = %d, want 1: its rule counts and last-seen times did change", writes["update/status *v1alpha1.AudiciaReport"])
	}
}
