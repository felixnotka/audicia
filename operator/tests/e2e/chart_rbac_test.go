//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"testing"

	authorizationv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TestChartClusterRole_GrantsEvents checks the chart's own ClusterRole. The
// suite binds the operator to cluster-admin, so a permission missing from the
// chart never shows there; a ServiceAccount bound only to the chart's role
// does. The operator records events through the events.k8s.io API
// (mgr.GetEventRecorder), not through core/v1 events.
func TestChartClusterRole_GrantsEvents(t *testing.T) {
	ctx := context.Background()
	suffix := uniqueSuffix()
	ns := "e2e-chart-rbac-" + suffix
	saName := "chart-role-only"

	createNamespace(ctx, t, ns)
	createServiceAccount(ctx, t, saName, ns)
	bindClusterRoleToSA(ctx, t, helmFullName, saName, ns, "e2e-chart-rbac-"+suffix)

	user := fmt.Sprintf("system:serviceaccount:%s:%s", ns, saName)
	for _, verb := range []string{"create", "patch"} {
		sar := &authorizationv1.SubjectAccessReview{
			Spec: authorizationv1.SubjectAccessReviewSpec{
				User:   user,
				Groups: []string{"system:serviceaccounts", "system:serviceaccounts:" + ns, "system:authenticated"},
				ResourceAttributes: &authorizationv1.ResourceAttributes{
					Namespace: ns,
					Group:     "events.k8s.io",
					Resource:  "events",
					Verb:      verb,
				},
			},
		}
		res, err := clientset.AuthorizationV1().SubjectAccessReviews().Create(ctx, sar, metav1.CreateOptions{})
		if err != nil {
			t.Fatalf("SubjectAccessReview %s events.events.k8s.io: %v", verb, err)
		}
		if !res.Status.Allowed {
			t.Errorf("chart ClusterRole %q does not allow %s on events.events.k8s.io: %s",
				helmFullName, verb, res.Status.Reason)
		}
	}
}
