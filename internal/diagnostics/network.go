package diagnostics

import (
	"fmt"
	"slices"

	"github.com/techie-ASK/kuberoottrace/internal/kube"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/validation"
)

type networkIndex struct {
	services  map[string]kube.Service
	endpoints map[string][]kube.EndpointSlice
	pods      []kube.Pod
}

func evaluateNetwork(result *Result, namespace string, pods kube.Collection[kube.Pod], data kube.NetworkData,
	currentController func(kube.Controller) (kube.Metadata, bool)) {
	index := networkIndex{services: make(map[string]kube.Service),
		endpoints: make(map[string][]kube.EndpointSlice)}
	for _, service := range data.Services.Items {
		if validIdentity(service.Metadata, namespace) {
			index.services[service.Metadata.Name] = service
		} else {
			markInvalid(&data.Services.State, &data.Services.Note)
		}
	}
	for _, slice := range data.Slices.Items {
		if validIdentity(slice.Metadata.Metadata, namespace) {
			index.endpoints[slice.Metadata.Labels.Service] = append(index.endpoints[slice.Metadata.Labels.Service], slice)
		} else {
			markInvalid(&data.Slices.State, &data.Slices.Note)
		}
	}
	for _, pod := range pods.Items {
		if validIdentity(pod.Metadata, namespace) {
			index.pods = append(index.pods, pod)
		} else {
			markInvalid(&pods.State, &pods.Note)
		}
	}

	serviceIdentity := func(s kube.Service) (kube.Metadata, bool) { return s.Metadata, true }
	assess(result, namespace, "Service", need(data.Services, data.Slices.State, data.Slices.Note), []workloadRule[kube.Service]{{
		"service.no-ready-endpoint", "warning",
		"The Service has no EndpointSlice endpoint marked ready or unknown and nonterminating.",
		"Check the Service selector, Pod readiness and EndpointSlice controller.",
		index.noReadyEndpoint,
	}}, serviceIdentity)
	assess(result, namespace, "Service", need(data.Services, pods.State, pods.Note), []workloadRule[kube.Service]{
		{"service.selector-mismatch", "warning", "No namespace Pods match the configured selector.",
			"Compare the selector with the intended workload's Pod labels.", index.selectorMismatch},
		{"service.target-port", "warning", "A named Service target port is missing from a selected Pod.",
			"Compare the target port name and protocol with the selected Pod's declared ports.", index.missingNamedPort},
	}, serviceIdentity)
	assess(result, namespace, "EndpointSlice", need(data.Slices, data.Services.State, data.Services.Note),
		[]workloadRule[kube.EndpointSlice]{{
			"endpointslice.service-consistency", "warning", "The slice references a missing Service or announces an incompatible Service port.",
			"Verify the EndpointSlice service-name label and reconciled target ports.", index.inconsistentSlice,
		}}, func(s kube.EndpointSlice) (kube.Metadata, bool) { return s.Metadata.Metadata, true })
	assess(result, namespace, "Ingress", need(data.Ingresses, data.Services.State, data.Services.Note), []workloadRule[kube.Ingress]{
		{"ingress.missing-service", "warning", "An Ingress backend references a Service absent in its namespace.",
			"Check the referenced Service name and the Ingress namespace.", index.missingBackend},
		{"ingress.backend-port", "warning", "An Ingress backend references a port the Service does not expose.",
			"Compare the backend's named or numeric port with the Service ports.", index.invalidBackendPort},
	}, func(i kube.Ingress) (kube.Metadata, bool) { return i.Metadata, true })
	assess(result, namespace, "NetworkPolicy", data.Policies, []workloadRule[kube.NetworkPolicy]{
		{"networkpolicy.empty-ingress", "info", "This policy supplies no ingress allow rules for its selected Pods.",
			"Review the full set of policies selecting affected Pods and verify the CNI enforces NetworkPolicy.",
			func(policy kube.NetworkPolicy) string {
				if len(policy.Spec.Ingress) == 0 && (len(policy.Spec.PolicyTypes) == 0 || slices.Contains(policy.Spec.PolicyTypes, "Ingress")) {
					return "ingress policy with zero ingress rules"
				}
				return ""
			}},
		{"networkpolicy.empty-egress", "info", "This policy supplies no egress allow rules for its selected Pods.",
			"Review the full set of policies selecting affected Pods and verify the CNI enforces NetworkPolicy.",
			func(policy kube.NetworkPolicy) string {
				if len(policy.Spec.Egress) == 0 && slices.Contains(policy.Spec.PolicyTypes, "Egress") {
					return "egress policy with zero egress rules"
				}
				return ""
			}},
	}, func(policy kube.NetworkPolicy) (kube.Metadata, bool) { return policy.Metadata, true })
	evaluateDNS(result, data, currentController)
}

func validIdentity(meta kube.Metadata, namespace string) bool {
	return meta.Namespace == namespace && len(validation.IsDNS1123Subdomain(meta.Name)) == 0
}

func markInvalid(state *kube.State, note *string) {
	if *state == kube.Complete {
		*state, *note = kube.Incomplete, "invalid or out-of-scope relationship data was ignored"
	}
}

// Missing relationships can only be inferred when the required collection is complete.
func need[T any](primary kube.Collection[T], required kube.State, note string) kube.Collection[T] {
	if required == kube.Complete {
		return primary
	}
	primary.Items = nil
	if primary.State == kube.Complete {
		primary.State, primary.Note = required, note
	}
	return primary
}

func (index networkIndex) noReadyEndpoint(service kube.Service) string {
	if service.Spec.Type == "ExternalName" {
		return ""
	}
	for _, slice := range index.endpoints[service.Metadata.Name] {
		for _, endpoint := range slice.Endpoints {
			conditions := endpoint.Conditions
			if (conditions.Ready == nil || *conditions.Ready) && (conditions.Terminating == nil || !*conditions.Terminating) {
				return ""
			}
		}
	}
	return "zero nonterminating endpoints with ready=true or ready unspecified"
}

func ServiceSelectsPod(service kube.Service, pod kube.Pod) bool {
	if len(service.Spec.Selector) == 0 || service.Spec.Type == "ExternalName" {
		return false
	}
	for key, expected := range service.Spec.Selector {
		if actual, ok := pod.Labels[key]; !ok || actual != expected {
			return false
		}
	}
	return true
}

func (index networkIndex) selectorMismatch(service kube.Service) string {
	if len(service.Spec.Selector) == 0 || service.Spec.Type == "ExternalName" {
		return ""
	}
	for _, pod := range index.pods {
		if ServiceSelectsPod(service, pod) {
			return ""
		}
	}
	return "zero Pod label sets match the Service selector"
}

func (index networkIndex) missingNamedPort(service kube.Service) string {
	for _, port := range service.Spec.Ports {
		if port.TargetPort.Type != intstr.String || len(validation.IsValidPortName(port.TargetPort.StrVal)) != 0 {
			continue
		}
		missing := 0
		for _, pod := range index.pods {
			if ServiceSelectsPod(service, pod) && !hasNamedPort(pod, port.TargetPort.StrVal, protocol(port.Protocol)) {
				missing++
			}
		}
		if missing > 0 {
			return fmt.Sprintf("targetPort=%s is missing from %d selected Pod(s)", port.TargetPort.StrVal, missing)
		}
	}
	return ""
}

func hasNamedPort(pod kube.Pod, name, proto string) bool {
	hasPort := func(container kube.ContainerSpec) bool {
		return slices.ContainsFunc(container.Ports, func(port kube.ContainerPort) bool {
			return port.Name == name && protocol(port.Protocol) == proto
		})
	}
	for _, container := range pod.Spec.Containers {
		if hasPort(container) {
			return true
		}
	}
	for _, container := range pod.Spec.InitContainers {
		if container.RestartPolicy == "Always" && hasPort(container) {
			return true
		}
	}
	return false
}

func protocol(value string) string {
	if value == "" {
		return "TCP"
	}
	return value
}

func (index networkIndex) inconsistentSlice(slice kube.EndpointSlice) string {
	serviceName := slice.Metadata.Labels.Service
	if len(validation.IsDNS1123Label(serviceName)) != 0 {
		return ""
	}
	service, exists := index.services[serviceName]
	if !exists {
		return "service-name=" + serviceName + " has no matching Service"
	}
	for _, port := range slice.Ports {
		name, proto := deref(port.Name), protocol(deref(port.Protocol))
		matches := slices.ContainsFunc(service.Spec.Ports, func(candidate kube.ServicePort) bool {
			if candidate.Name != name || protocol(candidate.Protocol) != proto {
				return false
			}
			if port.Port == nil || candidate.TargetPort.Type == intstr.String {
				return true
			}
			target := candidate.TargetPort.IntVal
			if target == 0 {
				target = candidate.Port
			}
			return *port.Port == target
		})
		if !matches {
			return "at least one advertised port has no matching Service port name, protocol and numeric target"
		}
	}
	return ""
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (index networkIndex) missingBackend(ingress kube.Ingress) string {
	for _, backend := range ingress.ServiceBackends() {
		if backend.Service == nil {
			continue
		}
		name := backend.Service.Name
		if len(validation.IsDNS1123Label(name)) == 0 {
			if _, exists := index.services[name]; !exists {
				return "backend Service " + name + " is absent"
			}
		}
	}
	return ""
}

func (index networkIndex) invalidBackendPort(ingress kube.Ingress) string {
	for _, backend := range ingress.ServiceBackends() {
		if backend.Service == nil {
			continue
		}
		service, exists := index.services[backend.Service.Name]
		if !exists {
			continue
		}
		ref := backend.Service.Port
		if !slices.ContainsFunc(service.Spec.Ports, func(port kube.ServicePort) bool {
			return (ref.Name != "" && ref.Name == port.Name) || (ref.Number > 0 && ref.Number == port.Port)
		}) {
			return "backend port is absent from Service " + service.Metadata.Name
		}
	}
	return ""
}

func evaluateDNS(result *Result, data kube.NetworkData, currentController func(kube.Controller) (kube.Metadata, bool)) {
	collection := data.DNS
	collection.Items = nil
	for _, workload := range data.DNS.Items {
		if workload.Metadata.Name == "coredns" {
			collection.Items = append(collection.Items, workload)
		}
	}
	if collection.State == kube.Complete && len(collection.Items) == 0 {
		collection.State, collection.Note = kube.Unsupported, "CoreDNS Deployment coredns was not present in the specified namespace"
	}
	assess(result, data.DNSNamespace, "Deployment", collection, []workloadRule[kube.Controller]{
		replicaRule("dns.coredns-replicas", "availableReplicas", func(c kube.Controller) int32 { return c.Status.AvailableReplicas }),
	}, currentController)
}
