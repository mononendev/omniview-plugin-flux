package flux

import (
	"context"
	"strings"
	"unicode/utf8"

	resource "github.com/omniviewdev/plugin-sdk/pkg/resource/v2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type finding struct {
	Kind                   string `json:"kind"`
	Namespace              string `json:"namespace"`
	Name                   string `json:"name"`
	Suspended              bool   `json:"suspended"`
	Ready                  *bool  `json:"ready"`
	Reason                 string `json:"reason"`
	Message                string `json:"message"`
	LastHandledReconcileAt string `json:"lastHandledReconcileAt"`
}
type kindCoverage struct {
	Kind    string              `json:"kind"`
	Pages   []resource.Coverage `json:"pages"`
	Stopped string              `json:"stopped,omitempty"`
}
type statusResult struct {
	Findings        []finding         `json:"findings"`
	Coverage        []kindCoverage    `json:"coverage"`
	CatalogCoverage resource.Coverage `json:"catalogCoverage"`
	Truncated       bool              `json:"truncated"`
	TruncatedKinds  []string          `json:"truncatedKinds"`
}

func clip(s string) string {
	if len(s) <= 1024 {
		return s
	}
	const marker = " [truncated]"
	s = s[:1024-len(marker)]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + marker
}

func findingFor(kind string, body map[string]any) (finding, bool) {
	meta, spec, status := objectMap(body["metadata"]), objectMap(body["spec"]), objectMap(body["status"])
	f := finding{Kind: kind, Namespace: stringField(meta, "namespace"), Name: stringField(meta, "name"), LastHandledReconcileAt: stringField(status, "lastHandledReconcileAt")}
	f.Suspended, _ = spec["suspend"].(bool)
	conditions, _ := status["conditions"].([]any)
	stalled := false
	var readyCondition map[string]any
	for _, item := range conditions {
		c := objectMap(item)
		if stringField(c, "type") == "Stalled" && stringField(c, "status") == "True" {
			stalled = true
			f.Reason, f.Message = clip(stringField(c, "reason")), clip(stringField(c, "message"))
		}
		if stringField(c, "type") == "Ready" {
			readyCondition = c
			switch stringField(c, "status") {
			case "True":
				b := true
				f.Ready = &b
			case "False":
				b := false
				f.Ready = &b
			}
			if !stalled {
				f.Reason, f.Message = clip(stringField(c, "reason")), clip(stringField(c, "message"))
			}
		}
	}
	static := staticObject(objectKey{Kind: kind}, body)
	if !static && !currentGeneration(meta, status, readyCondition) {
		f.Ready = nil
	}
	return f, f.Suspended || stalled || (f.Ready != nil && !*f.Ready) || (!static && f.Ready == nil)
}

const (
	statusPageSize    = 100
	statusMaxPages    = 10
	statusMaxExamined = 2000
	statusMaxFindings = 500
)

// status lists what needs attention among the Flux objects of the cluster: suspended, stalled, failing or not yet
// ready. By default it reads every kind the cluster serves; a kind that is not installed is not an error then, and is
// one when it is asked for by name.
func (c *fluxClient) status(ctx context.Context, namespace string, kinds []string) (statusResult, error) {
	result := statusResult{Findings: []finding{}, Coverage: []kindCoverage{}, CatalogCoverage: resource.Coverage{Kind: "complete"}, TruncatedKinds: []string{}}
	if unread := c.unreadKinds(); len(unread) > 0 {
		result.CatalogCoverage = resource.Coverage{Kind: "partial", Reason: "The cluster did not answer for: " + strings.Join(unread, ", ") + "."}
	}
	defaultKinds := kinds == nil
	if defaultKinds {
		for _, k := range c.servedKinds() {
			kinds = append(kinds, k.Kind)
		}
	}
	examined := 0
	seenKinds := map[string]bool{}
	for _, name := range kinds {
		k, ok := kindByName(name)
		if !ok {
			return result, invalidInput("kinds", name+" is not a Flux kind.")
		}
		if seenKinds[k.Kind] {
			continue
		}
		seenKinds[k.Kind] = true
		if _, served := c.gvrOf(k.Kind); !served {
			return result, resource.NewError("UNSUPPORTED", "The cluster does not serve "+k.Kind+".")
		}
		coverage := kindCoverage{Kind: k.Kind, Pages: []resource.Coverage{}}
		if examined >= statusMaxExamined || len(result.Findings) >= statusMaxFindings {
			coverage.Stopped = "overall limit"
			result.Truncated = true
			result.TruncatedKinds = append(result.TruncatedKinds, k.Kind)
			result.Coverage = append(result.Coverage, coverage)
			continue
		}
		resourceClient, err := c.resourceFor(k.Kind, namespace)
		if err != nil {
			return result, err
		}
		options := metav1.ListOptions{Limit: statusPageSize}
		for page := range statusMaxPages {
			list, err := resourceClient.List(ctx, options)
			if err != nil {
				return result, err
			}
			coverage.Pages = append(coverage.Pages, resource.Coverage{Kind: "complete"})
			for i := range list.Items {
				if examined >= statusMaxExamined || len(result.Findings) >= statusMaxFindings {
					coverage.Stopped = "overall limit"
					break
				}
				examined++
				if f, include := findingFor(k.Kind, list.Items[i].Object); include {
					result.Findings = append(result.Findings, f)
				}
			}
			next := list.GetContinue()
			if coverage.Stopped != "" || next == "" {
				break
			}
			if page == statusMaxPages-1 {
				coverage.Stopped = "page limit"
				break
			}
			options.Continue = next
		}
		if coverage.Stopped != "" {
			result.Truncated = true
			result.TruncatedKinds = append(result.TruncatedKinds, k.Kind)
		}
		result.Coverage = append(result.Coverage, coverage)
	}
	return result, nil
}
