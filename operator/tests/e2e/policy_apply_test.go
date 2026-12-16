//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/kubernetes"
	sigsyaml "sigs.k8s.io/yaml"

	audiciav1alpha1 "github.com/felixnotka/audicia/operator/pkg/apis/audicia.io/v1alpha1"
)

// TestSuggestedPolicyGrantsObservedAccess replaces a ServiceAccount's broad
// grant with the policy Audicia suggests for it, repeats the requests that
// were observed and expects none of them to be refused.
func TestSuggestedPolicyGrantsObservedAccess(t *testing.T) {
	ctx := context.Background()
	suffix := uniqueSuffix()
	ns := "e2e-apply-" + suffix
	other := "e2e-apply-other-" + suffix
	saName := "apply-sa"
	crName := "apply-broad-" + suffix

	createNamespace(ctx, t, ns)
	createNamespace(ctx, t, other)
	createServiceAccount(ctx, t, saName, ns)
	createClusterRole(ctx, t, crName, []rbacv1.PolicyRule{{
		APIGroups: []string{"", "apps"},
		Resources: []string{"*"},
		Verbs:     []string{"*"},
	}})
	bindClusterRoleToSAViaRoleBinding(ctx, t, crName, saName, ns, ns, "apply-broad")
	bindClusterRoleToSAViaRoleBinding(ctx, t, crName, saName, ns, other, "apply-broad")
	createAudiciaSource(ctx, t, "apply-source", ns, nil)

	actAsServiceAccount(ctx, t, saName, ns, func(cs *kubernetes.Clientset) {
		if err := applyWorkload(ctx, cs, ns, other, 1); err != nil {
			t.Fatalf("workload under the broad grant: %v", err)
		}
	})

	observed := []string{
		ns + "//pods/list",
		ns + "//configmaps/create",
		ns + "//configmaps/get",
		other + "/apps/deployments/list",
	}
	policy := waitForAudiciaPolicy(ctx, t, expectedPolicyName(saName), ns, func(p *audiciav1alpha1.AudiciaPolicy) bool {
		return grantsAll(p.Spec.Manifests, observed)
	}, defaultTimeout)

	// Replace the broad grant with the suggested policy.
	for _, bindingNS := range []string{ns, other} {
		rb := &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: "apply-broad", Namespace: bindingNS}}
		if err := k8sClient.Delete(ctx, rb); err != nil {
			t.Fatalf("delete broad binding in %s: %v", bindingNS, err)
		}
	}
	applyManifests(ctx, t, policy.Spec.Manifests)

	if err := workloadUntilAllowed(ctx, t, saName, ns, other); err != nil {
		if apierrors.IsForbidden(err) {
			t.Fatalf("the suggested policy refuses an observed request: %v\nmanifests:\n%s",
				err, strings.Join(policy.Spec.Manifests, "---\n"))
		}
		t.Fatalf("workload under the suggested policy: %v", err)
	}
	t.Logf("suggested policy grants every observed request (%d manifests)", len(policy.Spec.Manifests))
}

// applyWorkload lists pods and creates and reads a ConfigMap in ns, and lists
// Deployments in other.
func applyWorkload(ctx context.Context, cs *kubernetes.Clientset, ns, other string, round int) error {
	if _, err := cs.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{}); err != nil {
		return fmt.Errorf("list pods: %w", err)
	}
	name := fmt.Sprintf("apply-cm-%d", round)
	cm := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: name}}
	if _, err := cs.CoreV1().ConfigMaps(ns).Create(ctx, cm, metav1.CreateOptions{}); err != nil {
		return fmt.Errorf("create configmap: %w", err)
	}
	if _, err := cs.CoreV1().ConfigMaps(ns).Get(ctx, name, metav1.GetOptions{}); err != nil {
		return fmt.Errorf("get configmap: %w", err)
	}
	if _, err := cs.AppsV1().Deployments(other).List(ctx, metav1.ListOptions{}); err != nil {
		return fmt.Errorf("list deployments in %s: %w", other, err)
	}
	return nil
}

// workloadUntilAllowed repeats the workload as the ServiceAccount for up to
// 30 s: the authorizer picks up RBAC changes through its informers, so the
// first attempts may still be refused. It returns the last error.
func workloadUntilAllowed(ctx context.Context, t *testing.T, saName, ns, other string) error {
	t.Helper()
	var lastErr error
	deadline := time.Now().Add(30 * time.Second)
	for round := 2; time.Now().Before(deadline); round++ {
		actAsServiceAccount(ctx, t, saName, ns, func(cs *kubernetes.Clientset) {
			lastErr = applyWorkload(ctx, cs, ns, other, round)
		})
		if lastErr == nil {
			return nil
		}
		time.Sleep(pollInterval)
	}
	return lastErr
}

// grantsAll reports whether the Roles in manifests name every action, given
// as namespace/group/resource/verb. It only reads the manifests; whether the
// API server agrees is what the test checks.
func grantsAll(manifests []string, actions []string) bool {
	granted := map[string]bool{}
	for _, m := range manifests {
		var role rbacv1.Role
		if err := sigsyaml.Unmarshal([]byte(m), &role); err != nil || role.Kind != "Role" {
			continue
		}
		for _, r := range role.Rules {
			addActions(granted, role.Namespace, r)
		}
	}
	for _, a := range actions {
		star := a[:strings.LastIndex(a, "/")] + "/*"
		if !granted[a] && !granted[star] {
			return false
		}
	}
	return true
}

// addActions records every namespace/group/resource/verb a rule grants.
func addActions(granted map[string]bool, namespace string, r rbacv1.PolicyRule) {
	for _, g := range r.APIGroups {
		for _, res := range r.Resources {
			for _, v := range r.Verbs {
				granted[namespace+"/"+g+"/"+res+"/"+v] = true
			}
		}
	}
}

// applyManifests creates the objects of rendered RBAC manifests and removes
// them when the test ends.
func applyManifests(ctx context.Context, t *testing.T, manifests []string) {
	t.Helper()
	for _, m := range manifests {
		obj := &unstructured.Unstructured{}
		if err := sigsyaml.Unmarshal([]byte(m), &obj.Object); err != nil {
			t.Fatalf("decode manifest: %v\n%s", err, m)
		}
		if err := k8sClient.Create(ctx, obj); err != nil {
			t.Fatalf("create %s %s: %v", obj.GetKind(), obj.GetName(), err)
		}
		t.Cleanup(func() {
			_ = k8sClient.Delete(context.Background(), obj)
		})
	}
}
