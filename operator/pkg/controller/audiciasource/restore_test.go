package audiciasource

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/go-logr/logr"
	authnv1 "k8s.io/api/authentication/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	auditv1 "k8s.io/apiserver/pkg/apis/audit/v1"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"github.com/felixnotka/audicia/operator/pkg/aggregator"
	audiciav1alpha1 "github.com/felixnotka/audicia/operator/pkg/apis/audicia.io/v1alpha1"
	"github.com/felixnotka/audicia/operator/pkg/filter"
	"github.com/felixnotka/audicia/operator/pkg/strategy"
)

// storedReport returns a report as an earlier run of source would have left
// it for subject: one rule, observed count times, first seen at firstSeen.
func storedReport(t *testing.T, source *audiciav1alpha1.AudiciaSource, subject audiciav1alpha1.Subject, firstSeen time.Time, count int64) *audiciav1alpha1.AudiciaReport {
	t.Helper()
	report := &audiciav1alpha1.AudiciaReport{
		ObjectMeta: metav1.ObjectMeta{Name: reportNameFor(subject), Namespace: reportNamespaceFor(*source, subject)},
		Spec:       audiciav1alpha1.AudiciaReportSpec{Subject: subject},
		Status: audiciav1alpha1.AudiciaReportStatus{
			ObservedRules: []audiciav1alpha1.ObservedRule{{
				APIGroups: []string{""}, Resources: []string{"pods"}, Verbs: []string{"get"},
				Namespace: "default", FirstSeen: metav1.NewTime(firstSeen), LastSeen: metav1.NewTime(firstSeen), Count: count,
			}},
			EventsProcessed: count,
		},
	}
	if report.Namespace == source.Namespace {
		if err := controllerutil.SetControllerReference(source, report, newTestScheme()); err != nil {
			t.Fatalf("owner reference: %v", err)
		}
	}
	return report
}

func TestRestoreSubjects_OnlyReportsOfTheSource(t *testing.T) {
	source := &audiciav1alpha1.AudiciaSource{ObjectMeta: metav1.ObjectMeta{Name: "src", Namespace: "default", UID: "src-uid"}}
	other := &audiciav1alpha1.AudiciaSource{ObjectMeta: metav1.ObjectMeta{Name: "other", Namespace: "default", UID: "other-uid"}}
	seen := time.Now().Add(-time.Hour)

	alice := audiciav1alpha1.Subject{Kind: audiciav1alpha1.SubjectKindUser, Name: "alice"}
	bot := audiciav1alpha1.Subject{Kind: audiciav1alpha1.SubjectKindServiceAccount, Name: "bot", Namespace: "team"}
	carol := audiciav1alpha1.Subject{Kind: audiciav1alpha1.SubjectKindUser, Name: "carol"}
	// A report in a namespace this source never writes user reports to.
	elsewhere := storedReport(t, source, alice, seen, 1)
	elsewhere.Name = "report-dave"
	elsewhere.Namespace = "team"
	elsewhere.OwnerReferences = nil
	elsewhere.Spec.Subject = audiciav1alpha1.Subject{Kind: audiciav1alpha1.SubjectKindUser, Name: "dave"}

	r := newTestReconciler(source, other,
		storedReport(t, source, alice, seen, 1),
		storedReport(t, source, bot, seen, 1),
		storedReport(t, other, carol, seen, 1),
		elsewhere,
	)

	aggregators := map[string]*aggregator.Aggregator{}
	subjects := map[string]audiciav1alpha1.Subject{}
	r.restoreSubjects(context.Background(), *source, aggregators, subjects, logr.Discard())

	var got []string
	for key := range subjects {
		got = append(got, key)
	}
	sort.Strings(got)
	want := []string{subjectKeyString(alice), subjectKeyString(bot)}
	sort.Strings(want)
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("restored subjects = %v, want %v", got, want)
	}
}

// After a restart, the first flush must add to the earlier observations, not
// replace them with only what was seen since.
func TestEventLoop_RestartKeepsEarlierObservations(t *testing.T) {
	source := &audiciav1alpha1.AudiciaSource{
		ObjectMeta: metav1.ObjectMeta{Name: "src", Namespace: "default", UID: "src-uid"},
		Spec:       audiciav1alpha1.AudiciaSourceSpec{Checkpoint: audiciav1alpha1.CheckpointConfig{IntervalSeconds: 3600}},
	}
	bot := audiciav1alpha1.Subject{Kind: audiciav1alpha1.SubjectKindServiceAccount, Name: "bot", Namespace: "default"}
	firstSeen := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	r := newTestReconciler(source, storedReport(t, source, bot, firstSeen, 4))

	events := make(chan auditv1.Event, 2)
	events <- auditv1.Event{
		Verb:      "get",
		User:      authnv1.UserInfo{Username: "system:serviceaccount:default:bot"},
		ObjectRef: &auditv1.ObjectReference{Resource: "pods", Namespace: "default"},
	}
	events <- auditv1.Event{
		Verb:      "list",
		User:      authnv1.UserInfo{Username: "system:serviceaccount:default:bot"},
		ObjectRef: &auditv1.ObjectReference{Resource: "configmaps", Namespace: "default"},
	}
	close(events)

	filterChain, _ := filter.NewChain(nil)
	key := types.NamespacedName{Name: "src", Namespace: "default"}
	r.eventLoop(context.Background(), key, *source, strategy.NewEngine(audiciav1alpha1.PolicyStrategy{}), filterChain, &fakeIngestor{}, events)

	var report audiciav1alpha1.AudiciaReport
	if err := r.Get(context.Background(), types.NamespacedName{Name: reportNameFor(bot), Namespace: "default"}, &report); err != nil {
		t.Fatalf("get report: %v", err)
	}
	if report.Status.EventsProcessed != 6 {
		t.Errorf("EventsProcessed = %d, want 6 (4 before the restart, 2 after)", report.Status.EventsProcessed)
	}
	if len(report.Status.ObservedRules) != 2 {
		t.Fatalf("got %d rules, want 2: %+v", len(report.Status.ObservedRules), report.Status.ObservedRules)
	}
	for _, rule := range report.Status.ObservedRules {
		if rule.Resources[0] != "pods" {
			continue
		}
		if rule.Count != 5 {
			t.Errorf("pods get Count = %d, want 5", rule.Count)
		}
		if !rule.FirstSeen.Time.Equal(firstSeen) {
			t.Errorf("pods get FirstSeen = %v, want %v", rule.FirstSeen.Time, firstSeen)
		}
	}
}
