package aggregator

import (
	"sort"
	"sync"
	"time"

	audiciav1alpha1 "github.com/felixnotka/audicia/operator/pkg/apis/audicia.io/v1alpha1"
	"github.com/felixnotka/audicia/operator/pkg/normalizer"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ruleKey is the deduplication key for observed rules.
type ruleKey struct {
	APIGroup       string
	Resource       string
	Verb           string
	NonResourceURL string
	Namespace      string
}

// Aggregator deduplicates and merges observed rules per subject.
type Aggregator struct {
	mu     sync.RWMutex
	rules  map[ruleKey]*audiciav1alpha1.ObservedRule
	count  int64
	groups map[string]bool
}

// New creates a new Aggregator.
func New() *Aggregator {
	return &Aggregator{
		rules:  make(map[ruleKey]*audiciav1alpha1.ObservedRule),
		groups: make(map[string]bool),
	}
}

// Add records a canonical rule observation. For duplicate keys, Count is
// incremented and LastSeen is unconditionally overwritten with the given
// timestamp (callers are expected to supply events in chronological order).
// denied says the API server refused the request; it is counted in
// DeniedCount as well as in Count.
func (a *Aggregator) Add(rule normalizer.CanonicalRule, timestamp time.Time, denied bool) {
	key := ruleKey{
		APIGroup:       rule.APIGroup,
		Resource:       rule.Resource,
		Verb:           rule.Verb,
		NonResourceURL: rule.NonResourceURL,
		Namespace:      rule.Namespace,
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.count++
	now := metav1.NewTime(timestamp)

	var deniedCount int64
	if denied {
		deniedCount = 1
	}

	if existing, ok := a.rules[key]; ok {
		existing.Count++
		existing.DeniedCount += deniedCount
		existing.LastSeen = now
		return
	}

	observed := &audiciav1alpha1.ObservedRule{
		Verbs:       []string{rule.Verb},
		Namespace:   rule.Namespace,
		FirstSeen:   now,
		LastSeen:    now,
		Count:       1,
		DeniedCount: deniedCount,
	}

	if rule.NonResourceURL != "" {
		observed.NonResourceURLs = []string{rule.NonResourceURL}
		observed.APIGroups = []string{}
		observed.Resources = []string{}
	} else {
		observed.APIGroups = []string{rule.APIGroup}
		observed.Resources = []string{rule.Resource}
	}

	a.rules[key] = observed
}

// Restore seeds the aggregator with rules and an event count kept from an
// earlier run, so that what was observed survives a restart. Observations
// added afterwards merge into the restored rules as if they had been made in
// the same run. A rule listing several verbs, resources or URLs is split into
// one rule per combination, the form Add produces.
func (a *Aggregator) Restore(rules []audiciav1alpha1.ObservedRule, eventsProcessed int64) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.count += eventsProcessed
	for _, rule := range rules {
		for _, single := range splitRule(rule) {
			key := keyOf(single)
			if _, ok := a.rules[key]; !ok {
				a.rules[key] = single
			}
		}
	}
}

// splitRule returns one rule per verb and resource, or per verb and
// non-resource URL, each carrying the time stamps and count of rule.
func splitRule(rule audiciav1alpha1.ObservedRule) []*audiciav1alpha1.ObservedRule {
	var out []*audiciav1alpha1.ObservedRule
	add := func(verb string, apiGroups, resources, urls []string) {
		single := rule.DeepCopy()
		single.Verbs = []string{verb}
		single.APIGroups = apiGroups
		single.Resources = resources
		single.NonResourceURLs = urls
		out = append(out, single)
	}
	for _, verb := range rule.Verbs {
		for _, url := range rule.NonResourceURLs {
			add(verb, []string{}, []string{}, []string{url})
		}
		if len(rule.NonResourceURLs) > 0 {
			continue
		}
		for _, group := range rule.APIGroups {
			for _, resource := range rule.Resources {
				add(verb, []string{group}, []string{resource}, nil)
			}
		}
	}
	return out
}

// keyOf returns the deduplication key of a rule that holds one verb and one
// resource or non-resource URL.
func keyOf(rule *audiciav1alpha1.ObservedRule) ruleKey {
	return ruleKey{
		APIGroup:       firstElem(rule.APIGroups),
		Resource:       firstElem(rule.Resources),
		Verb:           firstElem(rule.Verbs),
		NonResourceURL: firstElem(rule.NonResourceURLs),
		Namespace:      rule.Namespace,
	}
}

// Rules returns the current aggregated rules as a deterministically sorted slice.
// Sorting order: Namespace, APIGroup, Resource, Verb (with non-resource URLs sorted after resources).
func (a *Aggregator) Rules() []audiciav1alpha1.ObservedRule {
	a.mu.RLock()
	defer a.mu.RUnlock()

	result := make([]audiciav1alpha1.ObservedRule, 0, len(a.rules))
	for _, rule := range a.rules {
		result = append(result, *rule)
	}

	sort.Slice(result, func(i, j int) bool {
		return ruleIsLess(result[i], result[j])
	})

	return result
}

// ruleIsLess compares two ObservedRules for deterministic sorting.
// Order: Namespace, APIGroup, Resource, Verb.
func ruleIsLess(a, b audiciav1alpha1.ObservedRule) bool {
	if a.Namespace != b.Namespace {
		return a.Namespace < b.Namespace
	}
	if ga, gb := firstElem(a.APIGroups), firstElem(b.APIGroups); ga != gb {
		return ga < gb
	}
	if ra, rb := firstElem(a.Resources), firstElem(b.Resources); ra != rb {
		return ra < rb
	}
	return firstElem(a.Verbs) < firstElem(b.Verbs)
}

// firstElem returns the first element of a string slice, or "" if empty.
func firstElem(s []string) string {
	if len(s) > 0 {
		return s[0]
	}
	return ""
}

// AddGroups records the groups a subject's request carried. Grants to these
// groups are part of what the subject may do.
func (a *Aggregator) AddGroups(groups []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, g := range groups {
		a.groups[g] = true
	}
}

// Groups returns the recorded groups in sorted order.
func (a *Aggregator) Groups() []string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	groups := make([]string, 0, len(a.groups))
	for g := range a.groups {
		groups = append(groups, g)
	}
	sort.Strings(groups)
	return groups
}

// EventsProcessed returns the total number of events aggregated.
func (a *Aggregator) EventsProcessed() int64 {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.count
}
