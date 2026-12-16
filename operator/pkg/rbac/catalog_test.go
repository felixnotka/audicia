package rbac

import (
	"errors"
	"reflect"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type fakeDiscovery struct {
	lists []*metav1.APIResourceList
	err   error
	calls int
}

func (f *fakeDiscovery) ServerGroupsAndResources() ([]*metav1.APIGroup, []*metav1.APIResourceList, error) {
	f.calls++
	return nil, f.lists, f.err
}

func resourceList(gv string, resources ...metav1.APIResource) *metav1.APIResourceList {
	return &metav1.APIResourceList{GroupVersion: gv, APIResources: resources}
}

func TestDiscoveryCatalog_MergesVersions(t *testing.T) {
	disco := &fakeDiscovery{lists: []*metav1.APIResourceList{
		resourceList("v1", metav1.APIResource{Name: "pods", Verbs: []string{"get", "list"}}),
		resourceList("autoscaling/v1", metav1.APIResource{Name: "horizontalpodautoscalers", Verbs: []string{"get"}}),
		resourceList("autoscaling/v2", metav1.APIResource{Name: "horizontalpodautoscalers", Verbs: []string{"get", "watch"}}),
	}}
	c := NewDiscoveryCatalog(disco, time.Hour)

	if got := c.Groups(); !reflect.DeepEqual(got, []string{"", "autoscaling"}) {
		t.Errorf("Groups = %v, want [\"\" autoscaling]", got)
	}
	want := []Resource{{Name: "horizontalpodautoscalers", Verbs: []string{"get", "watch"}}}
	if got := c.Resources("autoscaling"); !reflect.DeepEqual(got, want) {
		t.Errorf("Resources(autoscaling) = %+v, want %+v", got, want)
	}
	c.Resources("")
	if disco.calls != 1 {
		t.Errorf("discovery read %d times within its time to live, want 1", disco.calls)
	}
}

func TestDiscoveryCatalog_PartialFailureUsesWhatAnswered(t *testing.T) {
	disco := &fakeDiscovery{
		lists: []*metav1.APIResourceList{resourceList("v1", metav1.APIResource{Name: "pods", Verbs: []string{"get"}})},
		err:   errors.New("unable to retrieve the complete list of server APIs: metrics.k8s.io/v1beta1"),
	}
	c := NewDiscoveryCatalog(disco, time.Hour)
	if got := c.Resources(""); len(got) != 1 || got[0].Name != "pods" {
		t.Errorf("Resources(\"\") = %+v, want pods", got)
	}
}

func TestDiscoveryCatalog_KeepsLastListWhenDiscoveryFails(t *testing.T) {
	disco := &fakeDiscovery{lists: []*metav1.APIResourceList{
		resourceList("v1", metav1.APIResource{Name: "pods", Verbs: []string{"get"}}),
	}}
	c := NewDiscoveryCatalog(disco, 0) // read again on every call
	c.Groups()

	disco.lists, disco.err = nil, errors.New("connection refused")
	if got := c.Resources(""); len(got) != 1 {
		t.Errorf("after a failed read Resources(\"\") = %+v, want the last list", got)
	}
}
