package audiciasource

import (
	"context"
	"reflect"
	"testing"

	authnv1 "k8s.io/api/authentication/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	auditv1 "k8s.io/apiserver/pkg/apis/audit/v1"

	audiciav1alpha1 "github.com/felixnotka/audicia/operator/pkg/apis/audicia.io/v1alpha1"
	"github.com/felixnotka/audicia/operator/pkg/filter"
	"github.com/felixnotka/audicia/operator/pkg/rbac"
	"github.com/felixnotka/audicia/operator/pkg/strategy"
)

// A user whose access comes through a group binding gets a compliance block
// that counts that access, and the report records the groups.
func TestEventLoop_GrantsThroughGroupsCount(t *testing.T) {
	source := &audiciav1alpha1.AudiciaSource{
		ObjectMeta: metav1.ObjectMeta{Name: "src", Namespace: "default"},
		Spec:       audiciav1alpha1.AudiciaSourceSpec{Checkpoint: audiciav1alpha1.CheckpointConfig{IntervalSeconds: 3600}},
	}
	role := &rbacv1.Role{
		ObjectMeta: metav1.ObjectMeta{Name: "pod-reader", Namespace: "default"},
		Rules:      []rbacv1.PolicyRule{{APIGroups: []string{""}, Resources: []string{"pods"}, Verbs: []string{"get"}}},
	}
	binding := &rbacv1.RoleBinding{
		ObjectMeta: metav1.ObjectMeta{Name: "devs", Namespace: "default"},
		RoleRef:    rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: "pod-reader"},
		Subjects:   []rbacv1.Subject{{Kind: rbacv1.GroupKind, APIGroup: rbacv1.GroupName, Name: "devs"}},
	}
	r := newTestReconciler(source, role, binding)
	r.Resolver = rbac.NewResolver(r.Client)

	events := make(chan auditv1.Event, 1)
	events <- auditv1.Event{
		Verb:      "get",
		User:      authnv1.UserInfo{Username: "alice", Groups: []string{"system:authenticated", "devs"}},
		ObjectRef: &auditv1.ObjectReference{Resource: "pods", Namespace: "default"},
	}
	close(events)

	filterChain, _ := filter.NewChain(nil)
	key := types.NamespacedName{Name: "src", Namespace: "default"}
	r.eventLoop(context.Background(), key, *source, strategy.NewEngine(audiciav1alpha1.PolicyStrategy{}), filterChain, &fakeIngestor{}, events)

	alice := audiciav1alpha1.Subject{Kind: audiciav1alpha1.SubjectKindUser, Name: "alice"}
	var report audiciav1alpha1.AudiciaReport
	if err := r.Get(context.Background(), types.NamespacedName{Name: reportNameFor(alice), Namespace: "default"}, &report); err != nil {
		t.Fatalf("get report: %v", err)
	}
	if want := []string{"devs", "system:authenticated"}; !reflect.DeepEqual(report.Status.Groups, want) {
		t.Errorf("groups = %v, want %v", report.Status.Groups, want)
	}
	c := report.Status.Compliance
	if c == nil {
		t.Fatal("no compliance block: the grant through the group was not resolved")
	}
	if c.UsedCount != 1 || c.UncoveredCount != 0 || c.Score != 100 {
		t.Errorf("compliance used=%d uncovered=%d score=%d, want 1, 0, 100", c.UsedCount, c.UncoveredCount, c.Score)
	}
}
