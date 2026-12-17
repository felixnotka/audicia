package audiciasource

import (
	"context"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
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

// A ServiceAccount whose namespace was deleted can never get a report or a
// policy again. Before, every flush retried both writes five times and failed,
// for as long as the operator ran.
func TestFlushReports_DropsSubjectOfDeletedNamespace(t *testing.T) {
	source := audiciav1alpha1.AudiciaSource{ObjectMeta: metav1.ObjectMeta{Name: "src", Namespace: "default"}}
	creates := map[string]int{}
	s := newTestScheme()
	c := fake.NewClientBuilder().
		WithScheme(s).
		WithObjects(&source).
		WithStatusSubresource(&audiciav1alpha1.AudiciaReport{}, &audiciav1alpha1.AudiciaPolicy{}).
		WithInterceptorFuncs(interceptor.Funcs{
			// The API server refuses any object in a namespace that does not
			// exist with NotFound for the namespace itself.
			Create: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				creates[obj.GetNamespace()]++
				if obj.GetNamespace() == "gone" {
					return errors.NewNotFound(schema.GroupResource{Resource: "namespaces"}, "gone")
				}
				return cl.Create(ctx, obj, opts...)
			},
		}).
		Build()
	r := &Reconciler{
		Client:    c,
		Scheme:    s,
		Recorder:  events.NewFakeRecorder(100),
		pipelines: make(map[types.NamespacedName]*pipelineState),
	}
	engine := strategy.NewEngine(audiciav1alpha1.PolicyStrategy{})
	key := types.NamespacedName{Name: "src", Namespace: "default"}

	aggregators := map[string]*aggregator.Aggregator{}
	subjects := map[string]audiciav1alpha1.Subject{}
	for _, ns := range []string{"gone", "default"} {
		k := "ServiceAccount/" + ns + "/sa"
		subjects[k] = audiciav1alpha1.Subject{Kind: audiciav1alpha1.SubjectKindServiceAccount, Name: "sa", Namespace: ns}
		aggregators[k] = aggregator.New()
		aggregators[k].Add(normalizer.CanonicalRule{Resource: "pods", Verb: "get", Namespace: ns}, time.Now(), false)
	}

	r.flushReports(context.Background(), key, source, engine, aggregators, subjects)

	if creates["gone"] != 1 {
		t.Errorf("writes into the deleted namespace = %d, want 1: a missing namespace is not retried", creates["gone"])
	}
	if _, ok := subjects["ServiceAccount/gone/sa"]; ok {
		t.Error("subject of the deleted namespace is still tracked")
	}
	if _, ok := aggregators["ServiceAccount/gone/sa"]; ok {
		t.Error("aggregator of the deleted namespace is still tracked")
	}
	if _, ok := subjects["ServiceAccount/default/sa"]; !ok {
		t.Error("subject of an existing namespace was dropped")
	}

	creates["gone"] = 0
	r.flushReports(context.Background(), key, source, engine, aggregators, subjects)
	if creates["gone"] != 0 {
		t.Errorf("next flush still wrote into the deleted namespace %d times", creates["gone"])
	}
}

type noManifests struct{}

func (noManifests) GenerateManifests(audiciav1alpha1.Subject, []audiciav1alpha1.ObservedRule) ([]string, error) {
	return nil, nil
}

// When the strategy can express none of the observed rules, there is no
// policy to suggest. The API server rejects a policy without manifests, so
// writing one only produced an error on every flush.
func TestFlushPolicy_NoManifestsWritesNoPolicy(t *testing.T) {
	source := audiciav1alpha1.AudiciaSource{ObjectMeta: metav1.ObjectMeta{Name: "src", Namespace: "default"}}
	r := newTestReconciler(&source)
	subject := audiciav1alpha1.Subject{Kind: audiciav1alpha1.SubjectKindUser, Name: "alice"}
	rules := []audiciav1alpha1.ObservedRule{makeObservedRule("nodes", "list", "", time.Now())}

	if err := r.flushPolicy(context.Background(), source, noManifests{}, subject, rules, logr.Discard()); err != nil {
		t.Fatalf("flushPolicy: %v", err)
	}
	var policy audiciav1alpha1.AudiciaPolicy
	err := r.Get(context.Background(), types.NamespacedName{Name: "policy-alice", Namespace: "default"}, &policy)
	if !errors.IsNotFound(err) {
		t.Errorf("policy without manifests was written (get error: %v)", err)
	}
}

// A subject whose rules have all passed retention keeps nothing worth
// reporting. Before, it stayed tracked for as long as the operator ran and,
// since reports are restored at start, across restarts too: its empty report
// was written again on every flush, so deleting it never stuck.
func TestFlushReports_DropsSubjectWithoutRulesInRetention(t *testing.T) {
	source := audiciav1alpha1.AudiciaSource{ObjectMeta: metav1.ObjectMeta{Name: "src", Namespace: "default", UID: "src-uid"}}
	r := newTestReconciler(&source)
	engine := strategy.NewEngine(audiciav1alpha1.PolicyStrategy{})
	key := types.NamespacedName{Name: "src", Namespace: "default"}

	stale := audiciav1alpha1.Subject{Kind: audiciav1alpha1.SubjectKindUser, Name: "stale"}
	active := audiciav1alpha1.Subject{Kind: audiciav1alpha1.SubjectKindUser, Name: "active"}
	aggregators := map[string]*aggregator.Aggregator{}
	subjects := map[string]audiciav1alpha1.Subject{}
	for subject, lastSeen := range map[audiciav1alpha1.Subject]time.Time{
		stale:  time.Now().Add(-60 * 24 * time.Hour),
		active: time.Now().Add(-time.Hour),
	} {
		k := subjectKeyString(subject)
		subjects[k] = subject
		aggregators[k] = aggregator.New()
		aggregators[k].Restore([]audiciav1alpha1.ObservedRule{makeObservedRule("pods", "get", "default", lastSeen)}, 1)
	}

	r.flushReports(context.Background(), key, source, engine, aggregators, subjects)

	staleKey := types.NamespacedName{Name: reportNameFor(stale), Namespace: "default"}
	var report audiciav1alpha1.AudiciaReport
	if err := r.Get(context.Background(), staleKey, &report); err != nil {
		t.Fatalf("the last flush of the stale subject wrote no report: %v", err)
	}
	if len(report.Status.ObservedRules) != 0 {
		t.Errorf("stale report keeps %d rules past retention, want 0", len(report.Status.ObservedRules))
	}
	if _, ok := subjects[subjectKeyString(stale)]; ok {
		t.Error("subject without rules in retention is still tracked")
	}
	if _, ok := subjects[subjectKeyString(active)]; !ok {
		t.Error("subject with a rule in retention was dropped")
	}

	if err := r.Delete(context.Background(), &report); err != nil {
		t.Fatalf("delete report: %v", err)
	}
	r.flushReports(context.Background(), key, source, engine, aggregators, subjects)
	err := r.Get(context.Background(), staleKey, &report)
	if !errors.IsNotFound(err) {
		t.Errorf("deleted report of the stale subject came back (get error: %v)", err)
	}
}
