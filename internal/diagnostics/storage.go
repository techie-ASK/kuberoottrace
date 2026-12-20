package diagnostics

import (
	"github.com/techie-ASK/kuberoottrace/internal/kube"
	"k8s.io/apimachinery/pkg/util/validation"
)

func evaluateInfrastructure(result *Result, namespace string, pods kube.Collection[kube.Pod], data kube.InfrastructureData) {
	claims := data.Claims
	claimIdentity := func(c kube.Claim) (kube.Metadata, bool) { return c.Metadata, true }
	assess(result, namespace, "PersistentVolumeClaim", claims, []workloadRule[kube.Claim]{{
		"pvc.binding", "warning",
		"The claim has no usable binding in its reported state. Provisioning or binding may be pending or lost.",
		"Review claim events, volume binding mode, storage class and provisioner status.",
		func(claim kube.Claim) string {
			switch claim.Status.Phase {
			case "Pending", "Lost":
				return "phase=" + claim.Status.Phase
			case "Bound":
				if claim.Spec.VolumeName == "" {
					return "phase=Bound with no volumeName"
				}
			}
			return ""
		},
	}}, claimIdentity)

	byVolume := make(map[string]kube.Volume)
	for _, volume := range data.Volumes.Items {
		if validIdentity(volume.Metadata, "") {
			byVolume[volume.Metadata.Name] = volume
		} else {
			markInvalid(&data.Volumes.State, &data.Volumes.Note)
		}
	}
	assess(result, namespace, "PersistentVolumeClaim", need(claims, data.Volumes.State, data.Volumes.Note), []workloadRule[kube.Claim]{{
		"pvc.pv-inconsistent", "warning",
		"The bound claim and persistent volume disagree on the binding.",
		"Inspect both objects' status, the claim reference and the configured storage class.",
		func(claim kube.Claim) string {
			if claim.Status.Phase != "Bound" || len(validation.IsDNS1123Subdomain(claim.Spec.VolumeName)) != 0 {
				return ""
			}
			volume, exists := byVolume[claim.Spec.VolumeName]
			if !exists {
				return "bound persistent volume " + claim.Spec.VolumeName + " is absent"
			}
			ref := volume.Spec.ClaimRef
			if ref == nil || ref.Namespace != namespace || ref.Name != claim.Metadata.Name ||
				(claim.Metadata.UID != "" && ref.UID != claim.Metadata.UID) {
				return "persistent volume claimRef differs from the bound PVC identity"
			}
			if claim.Spec.StorageClassName != nil && *claim.Spec.StorageClassName != volume.Spec.StorageClassName {
				return "persistent volume and bound PVC storageClassName differ"
			}
			if volume.Status.Phase != "" && volume.Status.Phase != "Bound" {
				return "PVC phase=Bound while persistent volume phase is not Bound"
			}
			return ""
		},
	}}, claimIdentity)

	classes := make(map[string]bool)
	for _, class := range data.StorageClasses.Items {
		if validIdentity(class.Metadata, "") {
			classes[class.Metadata.Name] = true
		} else {
			markInvalid(&data.StorageClasses.State, &data.StorageClasses.Note)
		}
	}
	assess(result, namespace, "PersistentVolumeClaim", need(claims, data.StorageClasses.State, data.StorageClasses.Note),
		[]workloadRule[kube.Claim]{{
			"pvc.storage-class-missing", "warning",
			"The PVC references an explicit StorageClass absent from the API response.",
			"Verify the storage class name and the provisioning configuration for the workload.",
			func(claim kube.Claim) string {
				if class := claim.Spec.StorageClassName; class != nil && len(validation.IsDNS1123Subdomain(*class)) == 0 && !classes[*class] {
					return "StorageClass " + *class + " is absent"
				}
				return ""
			},
		}}, claimIdentity)
	evaluateNodes(result, namespace, pods, data.Nodes)
}
