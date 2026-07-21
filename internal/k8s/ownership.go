package k8s

import (
	"fmt"
	"strings"
)

var primaryKinds = map[string]struct{}{
	"Deployment":  {},
	"StatefulSet": {},
	"DaemonSet":   {},
	"Job":         {},
	"CronJob":     {},
}

func IsPrimaryWorkloadKind(kind string) bool {
	_, ok := primaryKinds[kind]
	return ok
}

type OwnerRef struct {
	Kind string
	Name string
	UID  string
}

type OwnerIndex map[string]OwnerRef

func BuildOwnerIndex(records []WorkloadRecord) OwnerIndex {
	idx := make(OwnerIndex)
	for _, rec := range records {
		if rec.Owner != nil {
			idx[ownerKey(rec.Kind, rec.Name)] = *rec.Owner
		}
	}
	return idx
}

func ownerKey(kind, name string) string {
	return strings.ToLower(kind) + "/" + name
}

func ResolvePodWorkload(podOwner OwnerRef, index OwnerIndex) (OwnerRef, bool) {
	current := podOwner
	for steps := 0; steps < 8; steps++ {
		if IsPrimaryWorkloadKind(current.Kind) {
			return current, true
		}
		parent, ok := index[ownerKey(current.Kind, current.Name)]
		if !ok {
			return OwnerRef{}, false
		}
		current = parent
	}
	return OwnerRef{}, false
}

func ResolvePodWorkloadFromChain(podOwners []OwnerRef, index OwnerIndex) (OwnerRef, bool) {
	if len(podOwners) == 0 {
		return OwnerRef{}, false
	}
	return ResolvePodWorkload(podOwners[0], index)
}

func WorkloadKey(namespace, kind, name string) string {
	return fmt.Sprintf("%s/%s/%s", namespace, kind, name)
}
