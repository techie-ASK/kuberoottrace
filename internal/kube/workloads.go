package kube

import (
	"context"
	"encoding/json"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
)

type NamespaceData struct {
	Pods           Collection[Pod]
	Events         Collection[PodEvent]
	Jobs           Collection[Job]
	Deployments    Collection[Controller]
	StatefulSets   Collection[Controller]
	DaemonSets     Collection[Controller]
	ReplicaSets    Collection[ReplicaSet]
	Network        NetworkData
	Infrastructure InfrastructureData
}

type ReplicaSet struct {
	Metadata Metadata `json:"metadata"`
}

type Job struct {
	Metadata Metadata `json:"metadata"`
	Spec     struct {
		Suspend bool `json:"suspend"`
	} `json:"spec"`
	Status struct {
		Conditions []Condition `json:"conditions"`
		Active     int32       `json:"active"`
	} `json:"status"`
}

type Controller struct {
	Metadata Metadata `json:"metadata"`
	Spec     struct {
		Replicas *int32 `json:"replicas"`
		Paused   bool   `json:"paused"`
	} `json:"spec"`
	Status struct {
		ObservedGeneration     int64       `json:"observedGeneration"`
		AvailableReplicas      int32       `json:"availableReplicas"`
		ReadyReplicas          int32       `json:"readyReplicas"`
		DesiredNumberScheduled int32       `json:"desiredNumberScheduled"`
		NumberReady            int32       `json:"numberReady"`
		Conditions             []Condition `json:"conditions"`
	} `json:"status"`
}

type PodEvent struct {
	Namespace     string
	Pod           string
	PodUID        string
	Probe         string
	VolumeFailure string
	NFSIndicator  bool
}

func (event *PodEvent) UnmarshalJSON(data []byte) error {
	var wire struct {
		Metadata       Metadata `json:"metadata"`
		Reason         string   `json:"reason"`
		Message        string   `json:"message"`
		InvolvedObject struct {
			Kind      string `json:"kind"`
			Namespace string `json:"namespace"`
			Name      string `json:"name"`
			UID       string `json:"uid"`
		} `json:"involvedObject"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*event = PodEvent{}
	ref := wire.InvolvedObject
	if ref.Kind != "Pod" || ref.Namespace != wire.Metadata.Namespace || ref.UID == "" {
		return nil
	}
	switch wire.Reason {
	case "Unhealthy":
		switch {
		case strings.HasPrefix(wire.Message, "Readiness probe failed:"):
			event.Probe = "readiness"
		case strings.HasPrefix(wire.Message, "Liveness probe failed:"):
			event.Probe = "liveness"
		default:
			return nil
		}
	case "FailedMount", "FailedAttachVolume":
		event.VolumeFailure = wire.Reason
		message := strings.ToLower(wire.Message)
		event.NFSIndicator = strings.Contains(message, "mount.nfs") || strings.Contains(message, " nfs ")
	default:
		return nil
	}
	event.Namespace, event.Pod, event.PodUID = ref.Namespace, ref.Name, ref.UID
	return nil
}

func (c *Client) ReadNamespace(ctx context.Context, options Scope) NamespaceData {
	namespace := options.Namespace
	if len(validation.IsDNS1123Label(namespace)) != 0 {
		return NamespaceData{Pods: Collection[Pod]{State: Incomplete, Note: "invalid namespace"}}
	}
	scope := "/namespaces/" + namespace
	return NamespaceData{
		Pods:           c.Pods(ctx, namespace),
		Events:         list[PodEvent](ctx, c, "/api/v1"+scope+"/events"),
		Jobs:           list[Job](ctx, c, "/apis/batch/v1"+scope+"/jobs"),
		Deployments:    list[Controller](ctx, c, "/apis/apps/v1"+scope+"/deployments"),
		StatefulSets:   list[Controller](ctx, c, "/apis/apps/v1"+scope+"/statefulsets"),
		DaemonSets:     list[Controller](ctx, c, "/apis/apps/v1"+scope+"/daemonsets"),
		ReplicaSets:    list[ReplicaSet](ctx, c, "/apis/apps/v1"+scope+"/replicasets"),
		Network:        c.readNetwork(ctx, scope, options.DNSNamespace),
		Infrastructure: c.readInfrastructure(ctx, scope, options.Cluster),
	}
}
