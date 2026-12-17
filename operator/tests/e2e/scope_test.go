//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	audiciav1alpha1 "github.com/felixnotka/audicia/operator/pkg/apis/audicia.io/v1alpha1"
)

// TestScopeMode verifies that PolicyStrategy.ScopeMode decides what happens to
// access observed without a namespace:
// RBAC manifests generated for non-SA subjects (users/groups).
// - ClusterScopeAllowed → ClusterRole + ClusterRoleBinding for it, Roles for the rest
// - NamespaceStrict     → Roles only; the report lists it as not expressible
func TestScopeMode(t *testing.T) {
	t.Run("ClusterScopeAllowed", testScopeModeClusterAllowed)
	t.Run("NamespaceStrict", testScopeModeNamespaceStrict)
}

func testScopeModeClusterAllowed(t *testing.T) {
	ctx := context.Background()
	suffix := uniqueSuffix()
	ns := "e2e-scope-clust-" + suffix
	userName := "scope-clust-user-" + suffix

	createNamespace(ctx, t, ns)

	spec := &audiciav1alpha1.AudiciaSourceSpec{
		SourceType: audiciav1alpha1.SourceTypeWebhook,
		Webhook: &audiciav1alpha1.WebhookConfig{
			Port:                8443,
			TLSSecretName:       "audicia-webhook-tls",
			RateLimitPerSecond:  100,
			MaxRequestBodyBytes: 1048576,
		},
		PolicyStrategy: audiciav1alpha1.PolicyStrategy{
			ScopeMode: audiciav1alpha1.ScopeModeClusterScopeAllowed,
		},
	}
	createAudiciaSource(ctx, t, "scope-clust-source", ns, spec)
	time.Sleep(5 * time.Second)

	httpClient, webhookURL := setupScopeWebhookClient(t)
	waitForWebhookReady(t, httpClient, webhookURL)

	// Namespaced access plus one cluster-scoped request.
	events := buildAuditEvents(userName, ns, []auditAction{
		{resource: "pods", verb: "get"},
		{resource: "pods", verb: "list"},
	})
	events.Items = append(events.Items, buildAuditEvents(userName, "", []auditAction{
		{resource: "nodes", verb: "list"},
	}).Items...)
	postAuditEvents(t, httpClient, webhookURL, events)

	// Wait for the report to be created.
	reportName := expectedReportName(userName)
	waitForPolicyReport(ctx, t, reportName, ns, defaultTimeout)

	// Wait for the corresponding AudiciaPolicy with manifests.
	policyName := expectedPolicyName(userName)
	policy := waitForAudiciaPolicy(ctx, t, policyName, ns, func(p *audiciav1alpha1.AudiciaPolicy) bool {
		return strings.Contains(strings.Join(p.Spec.Manifests, "\n"), "nodes")
	}, defaultTimeout)

	manifests := strings.Join(policy.Spec.Manifests, "\n---\n")

	// The cluster-scoped request goes into a ClusterRole, the namespaced ones
	// stay in a Role.
	if !strings.Contains(manifests, "kind: ClusterRoleBinding\n") {
		t.Error("expected ClusterRoleBinding in ClusterScopeAllowed mode")
	}
	if !strings.Contains(manifests, "kind: RoleBinding\n") {
		t.Error("expected RoleBinding for the namespaced access")
	}
	for _, m := range policy.Spec.Manifests {
		clusterRole := strings.Contains(m, "\nkind: ClusterRole\n")
		if clusterRole && strings.Contains(m, "pods") {
			t.Errorf("namespaced access widened to the cluster:\n%s", m)
		}
		if !clusterRole && strings.Contains(m, "nodes") {
			t.Errorf("cluster-scoped access outside the ClusterRole:\n%s", m)
		}
	}

	t.Logf("ScopeMode/ClusterScopeAllowed passed: ClusterRole for nodes, Role for pods")
}

func testScopeModeNamespaceStrict(t *testing.T) {
	time.Sleep(3 * time.Second) // Let previous webhook server release the port.

	ctx := context.Background()
	suffix := uniqueSuffix()
	ns := "e2e-scope-strict-" + suffix
	userName := "scope-strict-user-" + suffix

	createNamespace(ctx, t, ns)

	spec := &audiciav1alpha1.AudiciaSourceSpec{
		SourceType: audiciav1alpha1.SourceTypeWebhook,
		Webhook: &audiciav1alpha1.WebhookConfig{
			Port:                8443,
			TLSSecretName:       "audicia-webhook-tls",
			RateLimitPerSecond:  100,
			MaxRequestBodyBytes: 1048576,
		},
		PolicyStrategy: audiciav1alpha1.PolicyStrategy{
			ScopeMode: audiciav1alpha1.ScopeModeNamespaceStrict,
		},
	}
	createAudiciaSource(ctx, t, "scope-strict-source", ns, spec)
	time.Sleep(5 * time.Second)

	httpClient, webhookURL := setupScopeWebhookClient(t)
	waitForWebhookReady(t, httpClient, webhookURL)

	events := buildAuditEvents(userName, ns, []auditAction{
		{resource: "pods", verb: "get"},
		{resource: "configmaps", verb: "list"},
	})
	events.Items = append(events.Items, buildAuditEvents(userName, "", []auditAction{
		{resource: "nodes", verb: "list"},
	}).Items...)
	postAuditEvents(t, httpClient, webhookURL, events)

	// The report lists the cluster-scoped request the policy cannot grant.
	reportName := expectedReportName(userName)
	report := waitForPolicyReportCondition(ctx, t, reportName, ns, func(r *audiciav1alpha1.AudiciaReport) bool {
		return len(r.Status.NotExpressible) > 0
	}, defaultTimeout)
	if got := report.Status.NotExpressible; len(got) != 1 || got[0].Resources[0] != "nodes" {
		t.Errorf("notExpressible = %+v, want only the nodes rule", got)
	}

	// Wait for the corresponding AudiciaPolicy with manifests.
	policyName := expectedPolicyName(userName)
	policy := waitForAudiciaPolicy(ctx, t, policyName, ns, func(p *audiciav1alpha1.AudiciaPolicy) bool {
		return len(p.Spec.Manifests) > 0
	}, defaultTimeout)

	manifests := strings.Join(policy.Spec.Manifests, "\n---\n")

	// NamespaceStrict: Role + RoleBinding for the namespaced access only.
	if !strings.Contains(manifests, "kind: Role\n") {
		t.Error("expected Role in NamespaceStrict mode for user")
	}
	if !strings.Contains(manifests, "kind: RoleBinding\n") {
		t.Error("expected RoleBinding in NamespaceStrict mode for user")
	}
	if strings.Contains(manifests, "kind: ClusterRole\n") {
		t.Error("unexpected ClusterRole in NamespaceStrict mode")
	}
	if strings.Contains(manifests, "nodes") {
		t.Error("cluster-scoped access written into a Role")
	}

	t.Logf("ScopeMode/NamespaceStrict passed: Role only, nodes listed as not expressible")
}

// setupScopeWebhookClient creates a TLS-configured HTTP client with port-forward.
func setupScopeWebhookClient(t *testing.T) (*http.Client, string) {
	t.Helper()

	localPort := "18443"

	pfCtx, pfCancel := context.WithCancel(context.Background())
	pfCmd := exec.CommandContext(pfCtx, "kubectl", "port-forward",
		"-n", helmNamespace,
		"svc/"+helmFullName+"-webhook",
		localPort+":8443",
		"--context", "kind-"+kindClusterName)

	var pfStderr bytes.Buffer
	pfCmd.Stderr = &pfStderr
	if err := pfCmd.Start(); err != nil {
		pfCancel()
		t.Fatalf("start port-forward: %v", err)
	}
	t.Cleanup(func() {
		pfCancel()
		_ = pfCmd.Wait()
	})

	caPool := x509.NewCertPool()
	if !caPool.AppendCertsFromPEM(webhookCACert) {
		t.Fatal("failed to add webhook CA cert to pool")
	}

	httpClient := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs: caPool,
			},
		},
	}

	webhookURL := fmt.Sprintf("https://localhost:%s/", localPort)
	return httpClient, webhookURL
}
