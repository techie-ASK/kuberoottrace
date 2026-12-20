package kube

import (
	"context"
	"encoding/json"

	"k8s.io/apimachinery/pkg/api/resource"
)

type State string

const (
	Complete         State = "complete"
	Incomplete       State = "incomplete"
	Unsupported      State = "unsupported"
	PermissionDenied State = "permission-denied"
	Skipped          State = "skipped"
)

type Collection[T any] struct {
	Items []T
	State State
	Note  string
}

type NamespaceReader interface {
	ReadNamespace(ctx context.Context, scope Scope) NamespaceData
}

type Scope struct {
	Namespace    string
	DNSNamespace string
	Cluster      bool
}

// Only fields used by diagnostic rules are decoded.
type Pod struct {
	Metadata Metadata          `json:"metadata"`
	Spec     PodSpec           `json:"spec"`
	Status   PodStatus         `json:"status"`
	Labels   map[string]string `json:"-"`
}

func (p *Pod) UnmarshalJSON(data []byte) error {
	type podWire Pod
	wire := struct {
		podWire
		Metadata struct {
			Metadata
			Labels map[string]string `json:"labels"`
		} `json:"metadata"`
	}{}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*p = Pod(wire.podWire)
	p.Metadata, p.Labels = wire.Metadata.Metadata, wire.Metadata.Labels
	return nil
}

type Metadata struct {
	Name       string           `json:"name"`
	Namespace  string           `json:"namespace"`
	UID        string           `json:"uid"`
	Generation int64            `json:"generation"`
	Owners     []OwnerReference `json:"ownerReferences"`
}

type OwnerReference struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	UID        string `json:"uid"`
	Controller bool   `json:"controller"`
}

type PodSpec struct {
	Containers     []ContainerSpec   `json:"containers"`
	InitContainers []ContainerSpec   `json:"initContainers"`
	NodeName       string            `json:"nodeName"`
	NodeSelector   map[string]string `json:"nodeSelector"`
	Tolerations    []Toleration      `json:"tolerations"`
	Volumes        []PodVolume       `json:"volumes"`
	Resources      struct {
		Requests ComputeResources `json:"requests"`
	} `json:"resources"`
}

type PodVolume struct {
	Claim *struct {
		Name string `json:"claimName"`
	} `json:"persistentVolumeClaim"`
}

type ContainerSpec struct {
	Name          string          `json:"name"`
	Ports         []ContainerPort `json:"ports"`
	RestartPolicy string          `json:"restartPolicy"`
	Resources     struct {
		Requests ComputeResources `json:"requests"`
		Limits   ComputeResources `json:"limits"`
	} `json:"resources"`
}

type ContainerPort struct {
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
}

type ComputeResources struct {
	CPU    *resource.Quantity `json:"cpu"`
	Memory *resource.Quantity `json:"memory"`
}

type Condition struct {
	Type   string `json:"type"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

type PodStatus struct {
	Phase          string            `json:"phase"`
	Conditions     []Condition       `json:"conditions"`
	Containers     []ContainerStatus `json:"containerStatuses"`
	InitContainers []ContainerStatus `json:"initContainerStatuses"`
}

type ContainerStatus struct {
	Name      string         `json:"name"`
	Restarts  int32          `json:"restartCount"`
	State     ContainerState `json:"state"`
	LastState ContainerState `json:"lastState"`
}

type ContainerState struct {
	Waiting    *Reason `json:"waiting"`
	Terminated *Reason `json:"terminated"`
}

type Reason struct {
	Reason   string `json:"reason"`
	ExitCode int32  `json:"exitCode"`
}
