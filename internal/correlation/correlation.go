package correlation

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/techie-ASK/kuberoottrace/internal/diagnostics"
	"github.com/techie-ASK/kuberoottrace/internal/kube"
	"k8s.io/apimachinery/pkg/util/validation"
)

type EvidenceRef struct {
	RuleID   string               `json:"rule_id"`
	Resource diagnostics.Resource `json:"resource"`
	Subject  string               `json:"subject"`
	Evidence string               `json:"evidence"`
}

type Link struct {
	From diagnostics.Resource `json:"from"`
	To   diagnostics.Resource `json:"to"`
	Kind string               `json:"kind"`
}

type Group struct {
	PossibleCause   EvidenceRef            `json:"possible_cause"`
	Confidence      string                 `json:"confidence"`
	Affected        []diagnostics.Resource `json:"affected_resources"`
	Evidence        []EvidenceRef          `json:"evidence_refs"`
	Links           []Link                 `json:"observed_relationships"`
	Recommendations []string               `json:"recommendations"`
}

type groupData struct {
	evidence map[EvidenceRef]bool
	affected map[diagnostics.Resource]bool
	links    map[Link]bool
	actions  map[string]bool
}

type owner struct {
	resource diagnostics.Resource
	meta     kube.Metadata
}

func Build(namespace string, data kube.NamespaceData, findings []diagnostics.Finding) []Group {
	byResource := make(map[diagnostics.Resource][]diagnostics.Finding)
	for _, f := range findings {
		byResource[f.Resource] = append(byResource[f.Resource], f)
	}
	owners := indexOwners(namespace, data)
	impairedServices := make([]kube.Service, 0)
	for _, service := range data.Network.Services.Items {
		if valid(service.Metadata, namespace) {
			if _, impaired := firstRule(byResource[identity("Service", service.Metadata)], "service.no-ready-endpoint"); impaired {
				impairedServices = append(impairedServices, service)
			}
		}
	}
	endpoints := make(map[string][]kube.EndpointSlice)
	for _, slice := range data.Network.Slices.Items {
		if valid(slice.Metadata.Metadata, namespace) {
			service := slice.Metadata.Labels.Service
			endpoints[service] = append(endpoints[service], slice)
		}
	}
	grouped := make(map[EvidenceRef]*groupData)
	for _, pod := range data.Pods.Items {
		if !valid(pod.Metadata, namespace) {
			continue
		}
		podResource := identity("Pod", pod.Metadata)
		podFindings := byResource[podResource]
		podSignal, found := firstRule(podFindings, "pod.image-pull", "pod.init-failed", "pod.unschedulable",
			"pod.crash-loop", "pod.oom-killed", "pod.readiness-probe", "pod.volume-mount", "pod.liveness-probe")
		if !found {
			continue
		}
		related := slices.Clone(podFindings)
		links := ownerLinks(podResource, pod.Metadata, owners)
		for _, link := range links {
			related = append(related, byResource[link.To]...)
		}
		for _, service := range impairedServices {
			resource := identity("Service", service.Metadata)
			serviceFindings := byResource[resource]
			linkKind := "service-selector"
			if endpointTargetsPod(pod, endpoints[service.Metadata.Name]) {
				linkKind = "endpoint-target"
			} else if !diagnostics.ServiceSelectsPod(service, pod) {
				continue
			}
			links = append(links, Link{From: resource, To: podResource, Kind: linkKind})
			related = append(related, serviceFindings...)
		}
		candidates := upstream(pod, podFindings, byResource, data.Infrastructure)
		if len(candidates) == 0 {
			for _, finding := range related {
				if finding.Resource != podResource {
					addGroup(grouped, podSignal, related, links)
					break
				}
			}
			continue
		}
		for _, candidate := range candidates {
			addGroup(grouped, candidate.finding, related, append(slices.Clone(links), candidate.links...))
		}
	}

	result := make([]Group, 0, len(grouped))
	for _, cause := range slices.SortedFunc(maps.Keys(grouped), compareRef) {
		group := grouped[cause]
		result = append(result, Group{
			PossibleCause: cause, Confidence: "possible",
			Affected: slices.SortedFunc(maps.Keys(group.affected), compareResource),
			Evidence: slices.SortedFunc(maps.Keys(group.evidence), compareRef),
			Links: slices.SortedFunc(maps.Keys(group.links), func(a, b Link) int {
				return cmp.Or(compareResource(a.From, b.From), compareResource(a.To, b.To), cmp.Compare(a.Kind, b.Kind))
			}),
			Recommendations: slices.Sorted(maps.Keys(group.actions)),
		})
	}
	return result
}

func indexOwners(namespace string, data kube.NamespaceData) map[string]owner {
	index := make(map[string]owner)
	add := func(kind string, meta kube.Metadata) {
		if meta.UID != "" && valid(meta, namespace) {
			index[meta.UID] = owner{resource: identity(kind, meta), meta: meta}
		}
	}
	for _, rs := range data.ReplicaSets.Items {
		add("ReplicaSet", rs.Metadata)
	}
	for _, job := range data.Jobs.Items {
		add("Job", job.Metadata)
	}
	for _, group := range []struct {
		kind  string
		items []kube.Controller
	}{
		{"Deployment", data.Deployments.Items}, {"StatefulSet", data.StatefulSets.Items}, {"DaemonSet", data.DaemonSets.Items},
	} {
		for _, controller := range group.items {
			add(group.kind, controller.Metadata)
		}
	}
	return index
}

func ownerLinks(resource diagnostics.Resource, meta kube.Metadata, owners map[string]owner) []Link {
	var links []Link
	seen := make(map[string]bool)
	for len(links) < 4 {
		next := slices.IndexFunc(meta.Owners, func(ref kube.OwnerReference) bool {
			o, exists := owners[ref.UID]
			return ref.Controller && exists && !seen[ref.UID] && o.resource.Kind == ref.Kind && o.resource.Name == ref.Name
		})
		if next == -1 {
			break
		}
		uid := meta.Owners[next].UID
		seen[uid] = true
		parent := owners[uid]
		links = append(links, Link{From: resource, To: parent.resource, Kind: "controller-owner"})
		resource, meta = parent.resource, parent.meta
	}
	return links
}

func endpointTargetsPod(pod kube.Pod, slices []kube.EndpointSlice) bool {
	if pod.Metadata.UID == "" {
		return false
	}
	for _, slice := range slices {
		for _, endpoint := range slice.Endpoints {
			if ref := endpoint.Target; ref != nil && ref.Kind == "Pod" && ref.UID == pod.Metadata.UID &&
				ref.Name == pod.Metadata.Name && ref.Namespace == pod.Metadata.Namespace {
				return true
			}
		}
	}
	return false
}

type candidate struct {
	finding diagnostics.Finding
	links   []Link
}

func upstream(pod kube.Pod, symptoms []diagnostics.Finding, byResource map[diagnostics.Resource][]diagnostics.Finding,
	data kube.InfrastructureData) []candidate {
	var found []candidate
	podResource := identity("Pod", pod.Metadata)
	node := diagnostics.Resource{Kind: "Node", Name: pod.Spec.NodeName}
	if _, oom := firstRule(symptoms, "pod.oom-killed"); oom {
		if finding, exists := firstRule(byResource[node], "node.memory-pressure"); exists {
			found = append(found, candidate{finding, []Link{{From: podResource, To: node, Kind: "scheduled-node"}}})
		}
	}
	if _, volumeFailure := firstRule(symptoms, "pod.volume-mount"); !volumeFailure {
		return found
	}
	claimByName := make(map[string]kube.Claim)
	for _, claim := range data.Claims.Items {
		if valid(claim.Metadata, pod.Metadata.Namespace) {
			claimByName[claim.Metadata.Name] = claim
		}
	}
	for _, volume := range pod.Spec.Volumes {
		if volume.Claim == nil {
			continue
		}
		claim, exists := claimByName[volume.Claim.Name]
		if !exists {
			continue
		}
		resource := identity("PersistentVolumeClaim", claim.Metadata)
		finding, exists := firstRule(byResource[resource], "pvc.pv-inconsistent", "pvc.storage-class-missing", "pvc.binding")
		if !exists {
			continue
		}
		links := []Link{{From: podResource, To: resource, Kind: "declared-volume-claim"}}
		for _, bound := range data.Volumes.Items {
			if valid(bound.Metadata, "") && bound.Metadata.Name == claim.Spec.VolumeName {
				links = append(links, Link{From: resource, To: identity("PersistentVolume", bound.Metadata), Kind: "declared-persistent-volume"})
				break
			}
		}
		found = append(found, candidate{finding, links})
	}
	return found
}

func addGroup(groups map[EvidenceRef]*groupData, cause diagnostics.Finding, symptoms []diagnostics.Finding, links []Link) {
	ref := evidenceRef(cause)
	group := groups[ref]
	if group == nil {
		group = &groupData{evidence: make(map[EvidenceRef]bool), affected: make(map[diagnostics.Resource]bool),
			links: make(map[Link]bool), actions: make(map[string]bool)}
		groups[ref] = group
	}
	for _, finding := range append(slices.Clone(symptoms), cause) {
		group.evidence[evidenceRef(finding)] = true
		if finding.Resource != cause.Resource {
			group.affected[finding.Resource] = true
		}
		if finding.Recommendation != "" {
			group.actions[finding.Recommendation] = true
		}
	}
	for _, link := range links {
		group.links[link] = true
	}
}

func valid(meta kube.Metadata, namespace string) bool {
	return meta.Namespace == namespace && len(validation.IsDNS1123Subdomain(meta.Name)) == 0
}

func identity(kind string, meta kube.Metadata) diagnostics.Resource {
	return diagnostics.Resource{Kind: kind, Name: meta.Name, Namespace: meta.Namespace}
}

func evidenceRef(f diagnostics.Finding) EvidenceRef {
	return EvidenceRef{RuleID: f.RuleID, Resource: f.Resource, Subject: f.Subject, Evidence: f.Evidence}
}

func firstRule(findings []diagnostics.Finding, rules ...string) (diagnostics.Finding, bool) {
	for _, rule := range rules {
		var chosen diagnostics.Finding
		for _, f := range findings {
			if f.RuleID == rule && (chosen.RuleID == "" || compareRef(evidenceRef(f), evidenceRef(chosen)) < 0) {
				chosen = f
			}
		}
		if chosen.RuleID != "" {
			return chosen, true
		}
	}
	return diagnostics.Finding{}, false
}

func compareResource(a, b diagnostics.Resource) int {
	return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name))
}

func compareRef(a, b EvidenceRef) int {
	return cmp.Or(compareResource(a.Resource, b.Resource), strings.Compare(a.RuleID, b.RuleID),
		strings.Compare(a.Subject, b.Subject), strings.Compare(a.Evidence, b.Evidence))
}
