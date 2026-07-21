package k8s

import (
	"strings"

	corev1 "k8s.io/api/core/v1"
)

const (
	azureDiskCSIDriver = "disk.csi.azure.com"
	azureFileCSIDriver = "file.csi.azure.com"
	azureBlobCSIDriver = "blob.csi.azure.com"
)

type TemplateAnalysis struct {
	HostCandidates     []HostCandidate
	SecretRefs         []SecretRefRecord
	StorageMounts      []StorageMountRecord
	ConfigMapRefs      []ConfigMapRefRecord
	ServiceAccountName string
}

type SecretRefRecord struct {
	Namespace      string
	SecretName     string
	KeyName        string
	ConnectionKind string // inferred from key name only (postgresql, mongodb, ...); never from secret value
}

type ConfigMapRefRecord struct {
	Namespace     string
	ConfigMapName string
	KeyName       string
}

type StorageMountRecord struct {
	Namespace    string
	ClaimName    string
	VolumeName   string
	Driver       string
	ProviderID   string
	ResourceType string
	ResourceName string
}

type ConfigMapGetter interface {
	GetConfigMapData(namespace, name string) (map[string]string, error)
}

type VolumeGetter interface {
	GetPVC(namespace, name string) (claimName, volumeName string, err error)
	GetPV(volumeName string) (driver, volumeHandle string, err error)
}

type ServiceAccountGetter interface {
	GetServiceAccount(namespace, name string) (annotations map[string]string, err error)
}

func AnalyzePodTemplate(template corev1.PodTemplateSpec, namespace string, cmGetter ConfigMapGetter, volGetter VolumeGetter) (TemplateAnalysis, error) {
	var out TemplateAnalysis
	out.ServiceAccountName = template.Spec.ServiceAccountName
	if out.ServiceAccountName == "" {
		out.ServiceAccountName = template.Spec.DeprecatedServiceAccount
	}
	if out.ServiceAccountName == "" {
		out.ServiceAccountName = "default"
	}

	addHosts := func(cands []HostCandidate, hint ConnectionHint) {
		for _, c := range cands {
			out.HostCandidates = append(out.HostCandidates, ApplyHint(c, hint))
		}
	}

	for _, container := range template.Spec.Containers {
		for _, env := range container.Env {
			hint := InferConnectionFromKey(env.Name)
			if env.Value != "" {
				addHosts(ExtractHostnames(env.Value, "env:"+env.Name), hint)
			}
			if env.ValueFrom == nil {
				continue
			}
			if env.ValueFrom.ConfigMapKeyRef != nil {
				ref := env.ValueFrom.ConfigMapKeyRef
				out.ConfigMapRefs = append(out.ConfigMapRefs, ConfigMapRefRecord{
					Namespace:     namespace,
					ConfigMapName: ref.Name,
					KeyName:       ref.Key,
				})
				keyHint := InferConnectionFromKey(ref.Key)
				if keyHint.Kind == "" {
					keyHint = hint
				}
				if cmGetter != nil {
					data, err := cmGetter.GetConfigMapData(namespace, ref.Name)
					if err == nil {
						if val, ok := data[ref.Key]; ok {
							addHosts(ExtractHostnames(val, "configmap:"+ref.Name+"/"+ref.Key), keyHint)
						}
					}
				}
			}
			if env.ValueFrom.SecretKeyRef != nil {
				ref := env.ValueFrom.SecretKeyRef
				keyHint := InferConnectionFromKey(ref.Key)
				if keyHint.Kind == "" {
					keyHint = InferConnectionFromKey(env.Name)
				}
				// Never read Secret values — metadata + key-name inference only.
				out.SecretRefs = append(out.SecretRefs, SecretRefRecord{
					Namespace:      namespace,
					SecretName:     ref.Name,
					KeyName:        ref.Key,
					ConnectionKind: keyHint.Kind,
				})
			}
		}

		for _, ef := range container.EnvFrom {
			if ef.ConfigMapRef != nil && cmGetter != nil {
				name := ef.ConfigMapRef.Name
				data, err := cmGetter.GetConfigMapData(namespace, name)
				if err != nil {
					continue
				}
				for key, val := range data {
					out.ConfigMapRefs = append(out.ConfigMapRefs, ConfigMapRefRecord{
						Namespace: namespace, ConfigMapName: name, KeyName: key,
					})
					addHosts(ExtractHostnames(val, "configmap:"+name+"/"+key), InferConnectionFromKey(key))
				}
			}
			if ef.SecretRef != nil {
				// Record secret name only — do not list/read keys or values.
				out.SecretRefs = append(out.SecretRefs, SecretRefRecord{
					Namespace:  namespace,
					SecretName: ef.SecretRef.Name,
					KeyName:    "*",
				})
			}
		}
	}

	for _, vol := range template.Spec.Volumes {
		if vol.ConfigMap != nil && cmGetter != nil {
			name := vol.ConfigMap.Name
			data, err := cmGetter.GetConfigMapData(namespace, name)
			if err == nil {
				for key, val := range data {
					addHosts(ExtractHostnames(val, "configmap:"+name+"/"+key), InferConnectionFromKey(key))
				}
			}
		}
		if vol.PersistentVolumeClaim == nil || volGetter == nil {
			continue
		}
		claimName := vol.PersistentVolumeClaim.ClaimName
		_, volumeName, err := volGetter.GetPVC(namespace, claimName)
		if err != nil || volumeName == "" {
			continue
		}
		driver, handle, err := volGetter.GetPV(volumeName)
		if err != nil {
			continue
		}
		if !isAzureCSIDriver(driver) {
			continue
		}
		rec := StorageMountRecord{
			Namespace:  namespace,
			ClaimName:  claimName,
			VolumeName: volumeName,
			Driver:     driver,
			ProviderID: handle,
		}
		if providerType, name := parseAzureProviderID(handle); providerType != "" {
			rec.ResourceType = providerType
			rec.ResourceName = name
		}
		out.StorageMounts = append(out.StorageMounts, rec)
	}

	return out, nil
}

func isAzureCSIDriver(driver string) bool {
	switch driver {
	case azureDiskCSIDriver, azureFileCSIDriver, azureBlobCSIDriver:
		return true
	default:
		return false
	}
}

func parseAzureProviderID(handle string) (resourceType, name string) {
	if handle == "" {
		return "", ""
	}
	parts := strings.Split(strings.Trim(handle, "/"), "/")
	for i, part := range parts {
		if part == "providers" && i+2 < len(parts) {
			return parts[i+1] + "/" + parts[i+2], parts[len(parts)-1]
		}
	}
	return "", ""
}
