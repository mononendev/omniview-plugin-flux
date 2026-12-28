package flux

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/rest"
)

// discoveryServer answers /apis with one group and a resource list for each of its versions. A version with no list fails.
func discoveryServer(t *testing.T, group, preferred string, versions []string, lists map[string][]metav1.APIResource) *fluxClient {
	t.Helper()
	answer := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api":
			answer(w, metav1.APIVersions{})
			return
		case "/apis":
			g := metav1.APIGroup{Name: group, PreferredVersion: metav1.GroupVersionForDiscovery{GroupVersion: group + "/" + preferred, Version: preferred}}
			for _, v := range versions {
				g.Versions = append(g.Versions, metav1.GroupVersionForDiscovery{GroupVersion: group + "/" + v, Version: v})
			}
			answer(w, metav1.APIGroupList{Groups: []metav1.APIGroup{g}})
			return
		}
		for v, resources := range lists {
			if r.URL.Path == "/apis/"+group+"/"+v {
				answer(w, metav1.APIResourceList{GroupVersion: group + "/" + v, APIResources: resources})
				return
			}
		}
		http.Error(w, "no", http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)
	return &fluxClient{discovery: discovery.NewDiscoveryClientForConfigOrDie(&rest.Config{Host: server.URL})}
}

// Flux before 2.10 serves Alert and Provider only at a beta version, beside a preferred v1 that has the Receiver.
func TestDiscoverReadsAKindFromTheVersionThatServesIt(t *testing.T) {
	c := discoveryServer(t, groupNotification, "v1", []string{"v1", "v1beta3"}, map[string][]metav1.APIResource{
		"v1": {{Name: "receivers", Kind: "Receiver", Namespaced: true}},
		"v1beta3": {
			{Name: "alerts", Kind: "Alert", Namespaced: true}, {Name: "providers", Kind: "Provider", Namespaced: true},
			{Name: "receivers", Kind: "Receiver", Namespaced: true},
		},
	})
	if err := c.discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	for kind, version := range map[string]string{"Receiver": "v1", "Alert": "v1beta3", "Provider": "v1beta3"} {
		if gvr, ok := c.gvrOf(kind); !ok || gvr.Version != version {
			t.Errorf("%s: %v %v", kind, gvr, ok)
		}
	}
	if unread := c.unreadKinds(); len(unread) != 0 {
		t.Errorf("unread=%v", unread)
	}
}

func TestDiscoverNamesOnlyTheKindsAFailedVersionLeavesUnread(t *testing.T) {
	c := discoveryServer(t, groupNotification, "v1", []string{"v1", "v1beta3"}, map[string][]metav1.APIResource{
		"v1": {{Name: "receivers", Kind: "Receiver", Namespaced: true}},
	})
	if err := c.discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.gvrOf("Receiver"); !ok {
		t.Error("Receiver is not served")
	}
	if unread := c.unreadKinds(); len(unread) != 2 || unread[0] != "Alert" || unread[1] != "Provider" {
		t.Errorf("unread=%v", unread)
	}
}

func TestALateTeardownKeepsTheFactsOfTheNextStart(t *testing.T) {
	state := &catalogState{byConnection: map[string]catalogFacts{}}
	late, live := &fluxClient{}, &fluxClient{}
	state.set("c", catalogFacts{client: live})
	state.forget("c", late)
	if _, ok := state.get("c"); !ok {
		t.Fatal("the facts of the live client are gone")
	}
	state.forget("c", live)
	if _, ok := state.get("c"); ok {
		t.Fatal("the facts outlive their client")
	}
}
