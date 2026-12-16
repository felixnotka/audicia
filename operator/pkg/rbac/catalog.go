package rbac

import (
	"sort"
	"sync"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Resource is a resource the API server serves, with the verbs it supports.
// Subresources appear as "<resource>/<subresource>".
type Resource struct {
	Name  string
	Verbs []string
}

// Catalog lists what the API server serves, so that a wildcard in a grant can
// be counted as the resources and verbs it opens.
type Catalog interface {
	// Groups returns every API group the server serves; "" is the core group.
	Groups() []string
	// Resources returns the resources of group, subresources included.
	Resources(group string) []Resource
}

// groupsAndResources is the part of the discovery client the catalog uses.
type groupsAndResources interface {
	ServerGroupsAndResources() ([]*metav1.APIGroup, []*metav1.APIResourceList, error)
}

// DiscoveryCatalog is a Catalog read from the API server's discovery endpoints.
// It is read again once it is older than its time to live. When discovery
// fails, the catalog keeps the last list it read; when only some groups fail,
// it uses the groups that answered.
type DiscoveryCatalog struct {
	client groupsAndResources
	ttl    time.Duration

	mu      sync.Mutex
	fetched time.Time
	groups  map[string][]Resource
}

// NewDiscoveryCatalog returns a catalog that reads discovery through client.
func NewDiscoveryCatalog(client groupsAndResources, ttl time.Duration) *DiscoveryCatalog {
	return &DiscoveryCatalog{client: client, ttl: ttl}
}

// Groups returns the API groups in sorted order.
func (c *DiscoveryCatalog) Groups() []string {
	groups := c.load()
	names := make([]string, 0, len(groups))
	for g := range groups {
		names = append(names, g)
	}
	sort.Strings(names)
	return names
}

// Resources returns the resources of group in sorted order.
func (c *DiscoveryCatalog) Resources(group string) []Resource {
	return c.load()[group]
}

func (c *DiscoveryCatalog) load() map[string][]Resource {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.groups != nil && time.Since(c.fetched) < c.ttl {
		return c.groups
	}
	// Partial results come with an error naming the groups that failed.
	_, lists, _ := c.client.ServerGroupsAndResources()
	if len(lists) == 0 {
		return c.groups
	}
	c.groups = mergeVersions(lists)
	c.fetched = time.Now()
	return c.groups
}

// mergeVersions folds the resource lists of all versions of a group into one
// list per group, joining the verbs a resource supports in any version.
func mergeVersions(lists []*metav1.APIResourceList) map[string][]Resource {
	verbs := make(map[string]map[string]map[string]bool)
	for _, list := range lists {
		if list == nil {
			continue
		}
		gv, err := schema.ParseGroupVersion(list.GroupVersion)
		if err != nil {
			continue
		}
		addVerbs(verbs, gv.Group, list.APIResources)
	}

	groups := make(map[string][]Resource, len(verbs))
	for group, resources := range verbs {
		groups[group] = sortedResources(resources)
	}
	return groups
}

// addVerbs records the verbs of each resource of a group.
func addVerbs(verbs map[string]map[string]map[string]bool, group string, resources []metav1.APIResource) {
	if verbs[group] == nil {
		verbs[group] = make(map[string]map[string]bool)
	}
	for _, r := range resources {
		if verbs[group][r.Name] == nil {
			verbs[group][r.Name] = make(map[string]bool)
		}
		for _, v := range r.Verbs {
			verbs[group][r.Name][v] = true
		}
	}
}

// sortedResources turns a resource-to-verbs map into a list sorted by name.
func sortedResources(resources map[string]map[string]bool) []Resource {
	list := make([]Resource, 0, len(resources))
	for name, set := range resources {
		list = append(list, Resource{Name: name, Verbs: sortedKeys(set)})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list
}

func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
