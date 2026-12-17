package audiciasource

import (
	"context"
	"net/http"
	"testing"

	authnv1 "k8s.io/api/authentication/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	auditv1 "k8s.io/apiserver/pkg/apis/audit/v1"

	audiciav1alpha1 "github.com/felixnotka/audicia/operator/pkg/apis/audicia.io/v1alpha1"
	"github.com/felixnotka/audicia/operator/pkg/filter"
	"github.com/felixnotka/audicia/operator/pkg/strategy"
)

// A request the API server refused is still observed, and the report says
// how often each rule was denied, so a rule that was only ever denied shows.
func TestEventLoop_MarksDeniedRequests(t *testing.T) {
	source := &audiciav1alpha1.AudiciaSource{
		ObjectMeta: metav1.ObjectMeta{Name: "src", Namespace: "default"},
		Spec:       audiciav1alpha1.AudiciaSourceSpec{Checkpoint: audiciav1alpha1.CheckpointConfig{IntervalSeconds: 3600}},
	}
	r := newTestReconciler(source)

	event := func(resource string, code int32) auditv1.Event {
		return auditv1.Event{
			Verb:           "get",
			User:           authnv1.UserInfo{Username: "alice"},
			ObjectRef:      &auditv1.ObjectReference{Resource: resource, Namespace: "default"},
			ResponseStatus: &metav1.Status{Code: code},
		}
	}
	events := make(chan auditv1.Event, 3)
	events <- event("pods", http.StatusOK)
	events <- event("secrets", http.StatusForbidden)
	events <- event("secrets", http.StatusForbidden)
	close(events)

	filterChain, _ := filter.NewChain(nil)
	key := types.NamespacedName{Name: "src", Namespace: "default"}
	r.eventLoop(context.Background(), key, *source, strategy.NewEngine(audiciav1alpha1.PolicyStrategy{}), filterChain, &fakeIngestor{}, events)

	alice := audiciav1alpha1.Subject{Kind: audiciav1alpha1.SubjectKindUser, Name: "alice"}
	var report audiciav1alpha1.AudiciaReport
	if err := r.Get(context.Background(), types.NamespacedName{Name: reportNameFor(alice), Namespace: "default"}, &report); err != nil {
		t.Fatalf("get report: %v", err)
	}
	got := map[string][2]int64{}
	for _, rule := range report.Status.ObservedRules {
		got[rule.Resources[0]] = [2]int64{rule.Count, rule.DeniedCount}
	}
	if got["pods"] != [2]int64{1, 0} {
		t.Errorf("pods count/denied = %v, want [1 0]", got["pods"])
	}
	if got["secrets"] != [2]int64{2, 2} {
		t.Errorf("secrets count/denied = %v, want [2 2]: the rule was only ever denied", got["secrets"])
	}
}
