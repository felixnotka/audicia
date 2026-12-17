package audiciasource

import (
	"context"
	"testing"
	"time"

	"github.com/go-logr/logr"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	audiciav1alpha1 "github.com/felixnotka/audicia/operator/pkg/apis/audicia.io/v1alpha1"
)

// The report lists what the suggested policy cannot grant under the source's
// scope mode, so cluster-wide access does not drop out of sight.
func TestFlushReport_ListsNotExpressibleRules(t *testing.T) {
	subject := audiciav1alpha1.Subject{Kind: audiciav1alpha1.SubjectKindServiceAccount, Name: "sa", Namespace: "default"}
	rules := []audiciav1alpha1.ObservedRule{
		makeObservedRule("pods", "get", "default", time.Now()),
		makeObservedRule("nodes", "list", "", time.Now()),
	}

	for _, tc := range []struct {
		mode audiciav1alpha1.ScopeMode
		want int
	}{
		{audiciav1alpha1.ScopeModeNamespaceStrict, 1},
		{audiciav1alpha1.ScopeModeClusterScopeAllowed, 0},
	} {
		source := audiciav1alpha1.AudiciaSource{
			ObjectMeta: metav1.ObjectMeta{Name: "src", Namespace: "default"},
			Spec:       audiciav1alpha1.AudiciaSourceSpec{PolicyStrategy: audiciav1alpha1.PolicyStrategy{ScopeMode: tc.mode}},
		}
		r := newTestReconciler(&source)
		if err := r.flushReport(context.Background(), source, subject, rules, 2, nil, logr.Discard()); err != nil {
			t.Fatalf("%s: flushReport: %v", tc.mode, err)
		}
		var report audiciav1alpha1.AudiciaReport
		if err := r.Get(context.Background(), types.NamespacedName{Name: reportNameFor(subject), Namespace: "default"}, &report); err != nil {
			t.Fatalf("%s: get report: %v", tc.mode, err)
		}
		got := report.Status.NotExpressible
		if len(got) != tc.want {
			t.Errorf("%s: notExpressible = %+v, want %d rule(s)", tc.mode, got, tc.want)
		}
		if tc.want == 1 && got[0].Resources[0] != "nodes" {
			t.Errorf("%s: notExpressible = %+v, want the nodes rule", tc.mode, got)
		}
	}
}
