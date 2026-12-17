// Package diff compares observed RBAC usage against effective permissions
// and produces a ComplianceReport.
package diff

import (
	"sort"
	"strings"
	"time"

	audiciav1alpha1 "github.com/felixnotka/audicia/operator/pkg/apis/audicia.io/v1alpha1"
	"github.com/felixnotka/audicia/operator/pkg/rbac"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// sensitiveResources are resource types considered high-risk when granted
// but not observed in use.
var sensitiveResources = map[string]bool{
	"secrets":                         true,
	"nodes":                           true,
	"clusterroles":                    true,
	"clusterrolebindings":             true,
	"roles":                           true,
	"rolebindings":                    true,
	"mutatingwebhookconfigurations":   true,
	"validatingwebhookconfigurations": true,
	"certificatesigningrequests":      true,
	"tokenreviews":                    true,
	"subjectaccessreviews":            true,
	"selfsubjectaccessreviews":        true,
	"selfsubjectrulesreviews":         true,
	"persistentvolumes":               true,
	"storageclasses":                  true,
	"customresourcedefinitions":       true,
	"serviceaccounts/token":           true,
}

// standardVerbs are the verbs a wildcard opens on a resource the catalog does
// not know.
var standardVerbs = []string{"get", "list", "watch", "create", "update", "patch", "delete", "deletecollection"}

// nonResourceVerbs are the verbs a wildcard opens on a non-resource URL.
var nonResourceVerbs = []string{"get", "post", "put", "patch", "delete", "head"}

// Evaluate compares observed usage against effective permissions and returns
// a ComplianceReport. The report captures how much of the granted RBAC is
// actually being used, identifies excess grants, and flags sensitive resources
// and every grant made through a wildcard.
//
// Score formula: usedActions / grantedActions * 100
//   - an action is one verb on one resource of one API group, or one verb on
//     one non-resource URL
//   - grantedActions = the actions the effective rules grant; a wildcard counts
//     as every action it opens, as far as catalog knows them (with a nil
//     catalog, a wildcard group or resource counts as one)
//   - usedActions = the granted actions observed in use
//
// Counting actions rather than rules keeps a broad rule from passing for a
// narrow one: `*` on everything with one action used scores close to 0, not
// 100.
//
// Severity thresholds:
//   - Green  (>= 80): tight permissions, little excess
//   - Yellow (>= 50): moderate overprivilege
//   - Red    (< 50):  significant overprivilege
func Evaluate(observed []audiciav1alpha1.ObservedRule, effective []rbac.ScopedRule, catalog rbac.Catalog) *audiciav1alpha1.ComplianceReport {
	if len(effective) == 0 && len(observed) == 0 {
		return &audiciav1alpha1.ComplianceReport{
			Score:             100,
			Severity:          audiciav1alpha1.ComplianceSeverityGreen,
			LastEvaluatedTime: metav1.NewTime(time.Now()),
		}
	}

	// No effective permissions but there are observed rules → no RBAC resolved,
	// likely the resolver could not find any bindings. Return nil to indicate
	// that compliance could not be evaluated.
	if len(effective) == 0 {
		return nil
	}

	// The distinct actions each effective rule was observed covering.
	used := make([]map[string]bool, len(effective))
	var uncoveredCount int

	var uncoveredRules []audiciav1alpha1.ComplianceRule

	for _, obs := range observed {
		if !isCovered(obs, effective) {
			uncoveredCount++
			uncoveredRules = append(uncoveredRules, observedToComplianceRule(obs))
		}
		markUsed(obs, effective, used)
	}

	// Count used and excess effective rules, detect sensitive excess.
	usedCount, excessCount, sensitiveExcess, excessRules := classifyEffective(effective, used)

	grantedActions, usedActions := countActions(effective, used, catalog)
	score := int32(usedActions * 100 / grantedActions)
	severity := severityFromScore(score)
	wildcardRules := wildcardGrants(effective)

	// The effective rules arrive in whatever order the RBAC cache lists them;
	// sort the lists so an unchanged evaluation serialises identically.
	sortComplianceRules(excessRules)
	sortComplianceRules(uncoveredRules)
	sortComplianceRules(wildcardRules)

	return &audiciav1alpha1.ComplianceReport{
		Score:              score,
		Severity:           severity,
		UsedCount:          int32(usedCount),
		ExcessCount:        int32(excessCount),
		GrantedActions:     int32(grantedActions),
		UsedActions:        int32(usedActions),
		WildcardRules:      wildcardRules,
		UncoveredCount:     int32(uncoveredCount),
		HasSensitiveExcess: len(sensitiveExcess) > 0,
		SensitiveExcess:    sensitiveExcess,
		ExcessRules:        excessRules,
		UncoveredRules:     uncoveredRules,
		LastEvaluatedTime:  metav1.NewTime(time.Now()),
	}
}

// classifyEffective partitions effective rules into used and excess, and
// detects sensitive resources among the excess grants.
func classifyEffective(effective []rbac.ScopedRule, used []map[string]bool) (usedCount, excessCount int, sensitiveExcess []string, excessRules []audiciav1alpha1.ComplianceRule) {
	sensitiveSet := make(map[string]bool)

	for i, eff := range effective {
		if len(used[i]) > 0 {
			usedCount++
			continue
		}
		excessCount++
		excessRules = append(excessRules, scopedToComplianceRule(eff))
		collectSensitive(eff.Resources, sensitiveSet, &sensitiveExcess)
	}

	sort.Strings(sensitiveExcess)
	return
}

// collectSensitive appends any sensitive or wildcard resources to the excess list.
func collectSensitive(resources []string, seen map[string]bool, out *[]string) {
	for _, res := range resources {
		resLower := strings.ToLower(res)
		if sensitiveResources[resLower] && !seen[resLower] {
			seen[resLower] = true
			*out = append(*out, resLower)
		}
		if res == "*" && !seen["*"] {
			seen["*"] = true
			*out = append(*out, "* (all resources)")
		}
	}
}

// severityFromScore maps a compliance score to a severity level.
func severityFromScore(score int32) audiciav1alpha1.ComplianceSeverity {
	switch {
	case score >= 80:
		return audiciav1alpha1.ComplianceSeverityGreen
	case score >= 50:
		return audiciav1alpha1.ComplianceSeverityYellow
	default:
		return audiciav1alpha1.ComplianceSeverityRed
	}
}

// isCovered checks whether an observed rule is authorized by at least one
// effective RBAC rule.
func isCovered(obs audiciav1alpha1.ObservedRule, effective []rbac.ScopedRule) bool {
	// Non-resource URLs are matched separately.
	if len(obs.NonResourceURLs) > 0 {
		for _, eff := range effective {
			if matchesNonResourceURL(obs, eff) {
				return true
			}
		}
		return false
	}

	for _, eff := range effective {
		if matchesResourceRule(obs, eff) {
			return true
		}
	}
	return false
}

// markUsed records, for each effective rule that covers the observed rule, the
// action the observed rule exercised.
func markUsed(obs audiciav1alpha1.ObservedRule, effective []rbac.ScopedRule, used []map[string]bool) {
	matches := matchesResourceRule
	if len(obs.NonResourceURLs) > 0 {
		matches = matchesNonResourceURL
	}
	for i, eff := range effective {
		if !matches(obs, eff) {
			continue
		}
		if used[i] == nil {
			used[i] = make(map[string]bool)
		}
		used[i][actionKey(obs)] = true
	}
}

// actionKey names the action an observed rule exercised. Namespaces are left
// out: a rule granted cluster-wide is used once for a verb on a resource,
// however many namespaces it was used in.
func actionKey(obs audiciav1alpha1.ObservedRule) string {
	return strings.Join([]string{
		strings.Join(obs.NonResourceURLs, ","),
		strings.Join(obs.APIGroups, ","),
		strings.Join(obs.Resources, ","),
		strings.Join(obs.Verbs, ","),
	}, "|")
}

// countActions returns the actions the effective rules grant and how many of
// them were used. A rule is never counted as more used than it grants.
func countActions(effective []rbac.ScopedRule, used []map[string]bool, catalog rbac.Catalog) (granted, usedActions int) {
	for i, eff := range effective {
		n := grantedActions(eff, catalog)
		granted += n
		usedActions += min(len(used[i]), n)
	}
	return granted, usedActions
}

// grantedActions counts the actions one effective rule grants, at least one.
func grantedActions(rule rbac.ScopedRule, catalog rbac.Catalog) int {
	if len(rule.NonResourceURLs) > 0 {
		return max(len(rule.NonResourceURLs)*verbCount(rule.Verbs, nonResourceVerbs), 1)
	}
	n := 0
	for _, group := range expandGroups(rule.APIGroups, catalog) {
		for _, res := range expandResources(group, rule.Resources, catalog) {
			n += verbCount(rule.Verbs, res.Verbs)
		}
	}
	return max(n, 1)
}

// verbCount counts the verbs granted on a resource: for a wildcard, every verb
// the resource supports, or the fallback verbs when that is not known.
func verbCount(granted, supported []string) int {
	if !hasStar(granted) {
		return len(granted)
	}
	if len(supported) > 0 {
		return len(supported)
	}
	return len(standardVerbs)
}

// expandGroups returns the API groups a rule names, a wildcard replaced by
// every group the catalog knows.
func expandGroups(groups []string, catalog rbac.Catalog) []string {
	if catalog == nil || !hasStar(groups) {
		return groups
	}
	if known := catalog.Groups(); len(known) > 0 {
		return known
	}
	return groups
}

// expandResources returns the resources a rule names in one group: "*" as every
// resource of the group, "*/<sub>" as every resource with that subresource,
// each named resource as itself. In a group the catalog knows, a name the group
// does not serve opens nothing; in a group it does not know, each name counts
// once, with the verbs the rule grants.
func expandResources(group string, names []string, catalog rbac.Catalog) []rbac.Resource {
	var known []rbac.Resource
	if catalog != nil {
		known = catalog.Resources(group)
	}
	seen := make(map[string]bool)
	var out []rbac.Resource
	add := func(r rbac.Resource) {
		if !seen[r.Name] {
			seen[r.Name] = true
			out = append(out, r)
		}
	}
	for _, name := range names {
		matched := false
		for _, r := range known {
			if resourceMatches(name, r.Name) {
				add(r)
				matched = true
			}
		}
		if !matched && len(known) == 0 {
			add(rbac.Resource{Name: name})
		}
	}
	return out
}

// resourceMatches reports whether a resource name in a rule matches a resource
// the server serves, following RBAC: "*" matches all, "*/<sub>" every resource
// with that subresource.
func resourceMatches(pattern, resource string) bool {
	switch {
	case pattern == "*":
		return true
	case strings.HasPrefix(pattern, "*/"):
		return strings.HasSuffix(resource, pattern[1:])
	default:
		return pattern == resource
	}
}

// wildcardGrants returns the effective rules that grant through a wildcard,
// used or not.
func wildcardGrants(effective []rbac.ScopedRule) []audiciav1alpha1.ComplianceRule {
	var out []audiciav1alpha1.ComplianceRule
	for _, eff := range effective {
		if hasStar(eff.APIGroups) || hasStar(eff.Verbs) ||
			containsWildcard(eff.Resources) || containsWildcard(eff.NonResourceURLs) {
			out = append(out, scopedToComplianceRule(eff))
		}
	}
	return out
}

// hasStar reports whether list contains the wildcard "*" itself.
func hasStar(list []string) bool {
	for _, v := range list {
		if v == "*" {
			return true
		}
	}
	return false
}

// containsWildcard reports whether any entry is or contains "*", as in "*",
// "*/scale" or "/healthz*".
func containsWildcard(list []string) bool {
	for _, v := range list {
		if strings.Contains(v, "*") {
			return true
		}
	}
	return false
}

// matchesResourceRule checks whether a single effective rule covers the observed
// resource rule, respecting namespace scoping and wildcards.
//
// A rule restricted to resourceNames covers the observed rule as well: the
// aggregator keeps no object names, and a request the API server allowed only
// through such a rule was made on one of those names. Namespace-scoped rules
// only cover their own namespace; cluster-wide (ns="") rules cover all
// namespaces.
func matchesResourceRule(obs audiciav1alpha1.ObservedRule, eff rbac.ScopedRule) bool {
	// Namespace check: cluster-wide rules (eff.Namespace=="") cover all namespaces.
	// Namespace-scoped rules only cover their own namespace.
	if eff.Namespace != "" && eff.Namespace != obs.Namespace {
		return false
	}

	// Check apiGroups, resources, and verbs.
	if !sliceCovers(eff.APIGroups, obs.APIGroups) {
		return false
	}
	if !sliceCovers(eff.Resources, obs.Resources) {
		return false
	}
	if !sliceCovers(eff.Verbs, obs.Verbs) {
		return false
	}
	return true
}

// matchesNonResourceURL checks whether an effective rule covers the observed
// non-resource URL rule.
func matchesNonResourceURL(obs audiciav1alpha1.ObservedRule, eff rbac.ScopedRule) bool {
	if len(eff.NonResourceURLs) == 0 {
		return false
	}
	if !sliceCovers(eff.NonResourceURLs, obs.NonResourceURLs) {
		return false
	}
	if !sliceCovers(eff.Verbs, obs.Verbs) {
		return false
	}
	return true
}

// scopedToComplianceRule converts a ScopedRule to a ComplianceRule for CRD output.
func scopedToComplianceRule(r rbac.ScopedRule) audiciav1alpha1.ComplianceRule {
	return audiciav1alpha1.ComplianceRule{
		APIGroups:       emptyIfNil(r.APIGroups),
		Resources:       emptyIfNil(r.Resources),
		Verbs:           emptyIfNil(r.Verbs),
		NonResourceURLs: r.NonResourceURLs,
		Namespace:       r.Namespace,
	}
}

// observedToComplianceRule converts an ObservedRule to a ComplianceRule for CRD output.
func observedToComplianceRule(o audiciav1alpha1.ObservedRule) audiciav1alpha1.ComplianceRule {
	return audiciav1alpha1.ComplianceRule{
		APIGroups:       emptyIfNil(o.APIGroups),
		Resources:       emptyIfNil(o.Resources),
		Verbs:           emptyIfNil(o.Verbs),
		NonResourceURLs: o.NonResourceURLs,
		Namespace:       o.Namespace,
	}
}

// emptyIfNil returns an empty slice if the input is nil, ensuring JSON
// serialization produces [] instead of null for required CRD fields.
func emptyIfNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// sliceCovers returns true if every element in required is present in granted.
// A wildcard "*" in granted covers everything. Returns true when required is empty.
func sliceCovers(granted, required []string) bool {
	for _, g := range granted {
		if g == "*" {
			return true
		}
	}
	grantedSet := make(map[string]bool, len(granted))
	for _, g := range granted {
		grantedSet[g] = true
	}
	for _, r := range required {
		if !grantedSet[r] {
			return false
		}
	}
	return true
}

// sortComplianceRules orders compliance rules by what they grant.
func sortComplianceRules(rules []audiciav1alpha1.ComplianceRule) {
	key := func(r audiciav1alpha1.ComplianceRule) string {
		return strings.Join([]string{
			r.Namespace,
			strings.Join(r.NonResourceURLs, ","),
			strings.Join(r.APIGroups, ","),
			strings.Join(r.Resources, ","),
			strings.Join(r.Verbs, ","),
		}, "|")
	}
	sort.SliceStable(rules, func(i, j int) bool { return key(rules[i]) < key(rules[j]) })
}
