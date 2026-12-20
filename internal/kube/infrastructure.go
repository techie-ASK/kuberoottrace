package kube

import "context"

type InfrastructureData struct {
	Claims         Collection[Claim]
	Volumes        Collection[Volume]
	StorageClasses Collection[StorageClass]
	Nodes          Collection[Node]
}

func SkippedInfrastructure() InfrastructureData {
	return InfrastructureData{
		Claims: Collection[Claim]{State: Skipped}, Volumes: Collection[Volume]{State: Skipped},
		StorageClasses: Collection[StorageClass]{State: Skipped}, Nodes: Collection[Node]{State: Skipped},
	}
}

type Claim struct {
	Metadata Metadata `json:"metadata"`
	Spec     struct {
		VolumeName       string  `json:"volumeName"`
		StorageClassName *string `json:"storageClassName"`
	} `json:"spec"`
	Status struct {
		Phase string `json:"phase"`
	} `json:"status"`
}

type Volume struct {
	Metadata Metadata `json:"metadata"`
	Spec     struct {
		ClaimRef *struct {
			Namespace string `json:"namespace"`
			Name      string `json:"name"`
			UID       string `json:"uid"`
		} `json:"claimRef"`
		StorageClassName string `json:"storageClassName"`
	} `json:"spec"`
	Status struct {
		Phase string `json:"phase"`
	} `json:"status"`
}

type StorageClass struct {
	Metadata Metadata `json:"metadata"`
}

type Node struct {
	Metadata struct {
		Metadata
		Labels map[string]string `json:"labels"`
	} `json:"metadata"`
	Spec struct {
		Unschedulable bool    `json:"unschedulable"`
		Taints        []Taint `json:"taints"`
	} `json:"spec"`
	Status struct {
		Allocatable ComputeResources `json:"allocatable"`
		Conditions  []Condition      `json:"conditions"`
	} `json:"status"`
}

type Taint struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Effect string `json:"effect"`
}

type Toleration struct {
	Taint
	Operator string `json:"operator"`
}

func (c *Client) readInfrastructure(ctx context.Context, namespacePath string, cluster bool) InfrastructureData {
	data := SkippedInfrastructure()
	data.Claims = list[Claim](ctx, c, "/api/v1"+namespacePath+"/persistentvolumeclaims")
	if !cluster {
		data.Volumes.Note = "set --cluster-scope to inspect persistent volumes"
		data.StorageClasses.Note = "set --cluster-scope to inspect storage classes"
		data.Nodes.Note = "set --cluster-scope to inspect nodes"
		return data
	}
	data.Volumes = list[Volume](ctx, c, "/api/v1/persistentvolumes")
	data.StorageClasses = list[StorageClass](ctx, c, "/apis/storage.k8s.io/v1/storageclasses")
	data.Nodes = list[Node](ctx, c, "/api/v1/nodes")
	return data
}
