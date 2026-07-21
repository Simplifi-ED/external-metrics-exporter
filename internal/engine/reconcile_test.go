package engine

import (
	"context"
	"path/filepath"
	"testing"

	corev1 "k8s.io/api/core/v1"

	"github.com/omnivya/external-metrics-exporter/internal/k8s"
	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

type fakeDiscoverer struct {
	workloads       []k8s.WorkloadRecord
	pods            []k8s.PodRecord
	configMaps      map[string]map[string]string
	pvcs            map[string]string
	pvs             map[string]pvInfo
	serviceAccounts map[string]map[string]string
}

type pvInfo struct {
	driver string
	handle string
}

func (f *fakeDiscoverer) ListWorkloads(context.Context) ([]k8s.WorkloadRecord, error) {
	return f.workloads, nil
}

func (f *fakeDiscoverer) ListPods(context.Context) ([]k8s.PodRecord, error) {
	return f.pods, nil
}

func (f *fakeDiscoverer) GetConfigMapData(namespace, name string) (map[string]string, error) {
	if f.configMaps == nil {
		return map[string]string{}, nil
	}
	key := namespace + "/" + name
	if data, ok := f.configMaps[key]; ok {
		return data, nil
	}
	return map[string]string{}, nil
}

func (f *fakeDiscoverer) GetPVC(namespace, name string) (string, string, error) {
	if f.pvcs == nil {
		return name, "", nil
	}
	key := namespace + "/" + name
	return name, f.pvcs[key], nil
}

func (f *fakeDiscoverer) GetPV(volumeName string) (string, string, error) {
	if f.pvs == nil {
		return "", "", nil
	}
	info, ok := f.pvs[volumeName]
	if !ok {
		return "", "", nil
	}
	return info.driver, info.handle, nil
}

func (f *fakeDiscoverer) GetServiceAccount(namespace, name string) (map[string]string, error) {
	if f.serviceAccounts == nil {
		return map[string]string{}, nil
	}
	key := namespace + "/" + name
	if ann, ok := f.serviceAccounts[key]; ok {
		return ann, nil
	}
	return map[string]string{}, nil
}

func TestDiscoverDeploymentAndDeclaredEndpoint(t *testing.T) {
	t.Parallel()
	st := openTestStore(t)
	eng := Engine{Store: st, TenantID: "tenant-a", ClusterID: "cluster-a", ClusterName: "cluster-a"}

	fd := &fakeDiscoverer{
		workloads: []k8s.WorkloadRecord{{
			Namespace: "application",
			Kind:      "Deployment",
			Name:      "api-workload",
			UID:       "dep-1",
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Name: "app",
						Env: []corev1.EnvVar{{
							Name:  "STORAGE",
							Value: "https://storage-account.blob.core.windows.net/container",
						}},
					}},
				},
			},
		}},
	}

	if err := eng.Run(context.Background(), fd); err != nil {
		t.Fatalf("run: %v", err)
	}

	wid := model.WorkloadID("tenant-a", "cluster-a", "application", "Deployment", "api-workload")
	w, err := st.GetWorkload(wid)
	if err != nil {
		t.Fatalf("get workload: %v", err)
	}
	if w.Kind != "Deployment" || w.Namespace != "application" || w.Name != "api-workload" {
		t.Fatalf("unexpected workload: %+v", w)
	}

	deps, err := st.ListWorkloadDependencies(wid)
	if err != nil {
		t.Fatalf("deps: %v", err)
	}
	if len(deps) != 1 {
		t.Fatalf("expected 1 dependency, got %d", len(deps))
	}
	if deps[0].Evidence[0].Type != model.EvidenceDeclared {
		t.Fatalf("expected declared evidence, got %s", deps[0].Evidence[0].Type)
	}
}

func TestPodOwnershipViaReplicaSet(t *testing.T) {
	t.Parallel()
	st := openTestStore(t)
	eng := Engine{Store: st, TenantID: "tenant-a", ClusterID: "cluster-a", ClusterName: "cluster-a"}

	fd := &fakeDiscoverer{
		workloads: []k8s.WorkloadRecord{
			{
				Namespace: "application",
				Kind:      "Deployment",
				Name:      "api-workload",
				UID:       "dep-1",
				Template:  corev1.PodTemplateSpec{},
			},
			{
				Namespace: "application",
				Kind:      "ReplicaSet",
				Name:      "api-workload-rs",
				Owner:     &k8s.OwnerRef{Kind: "Deployment", Name: "api-workload"},
				Template:  corev1.PodTemplateSpec{},
			},
		},
		pods: []k8s.PodRecord{{
			Namespace: "application",
			Name:      "api-workload-pod",
			UID:       "pod-1",
			Owner:     k8s.OwnerRef{Kind: "ReplicaSet", Name: "api-workload-rs"},
		}},
	}

	if err := eng.Run(context.Background(), fd); err != nil {
		t.Fatalf("run: %v", err)
	}

	wid := model.WorkloadID("tenant-a", "cluster-a", "application", "Deployment", "api-workload")
	rsID := model.WorkloadID("tenant-a", "cluster-a", "application", "ReplicaSet", "api-workload-rs")
	if _, err := st.GetWorkload(rsID); err == nil {
		t.Fatalf("replicaset should not be stored as primary workload")
	}
	workloads, _ := st.ListWorkloads("tenant-a", true)
	if len(workloads) != 1 || workloads[0].ID != wid {
		t.Fatalf("expected only deployment workload, got %+v", workloads)
	}
}

func TestConfigMapDeclaredEndpoint(t *testing.T) {
	t.Parallel()
	st := openTestStore(t)
	eng := Engine{Store: st, TenantID: "tenant-a", ClusterID: "cluster-a", ClusterName: "cluster-a"}

	fd := &fakeDiscoverer{
		workloads: []k8s.WorkloadRecord{{
			Namespace: "application",
			Kind:      "Deployment",
			Name:      "api-workload",
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Env: []corev1.EnvVar{{
							Name: "DB_HOST",
							ValueFrom: &corev1.EnvVarSource{
								ConfigMapKeyRef: &corev1.ConfigMapKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: "app-config"},
									Key:                  "host",
								},
							},
						}},
					}},
				},
			},
		}},
		configMaps: map[string]map[string]string{
			"application/app-config": {"host": "database.postgres.database.azure.com"},
		},
	}

	if err := eng.Run(context.Background(), fd); err != nil {
		t.Fatalf("run: %v", err)
	}
	wid := model.WorkloadID("tenant-a", "cluster-a", "application", "Deployment", "api-workload")
	deps, err := st.ListWorkloadDependencies(wid)
	if err != nil || len(deps) == 0 {
		t.Fatalf("expected dependency from configmap")
	}
}

func TestDiscoverStandardDatabaseConnectionStrings(t *testing.T) {
	t.Parallel()
	st := openTestStore(t)
	eng := Engine{Store: st, TenantID: "tenant-a", ClusterID: "cluster-a", ClusterName: "cluster-a"}

	fd := &fakeDiscoverer{
		workloads: []k8s.WorkloadRecord{{
			Namespace: "application",
			Kind:      "Deployment",
			Name:      "shop",
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Env: []corev1.EnvVar{
							{Name: "DATABASE_URL", Value: "postgres://u:p@pg.prod.example.com:5432/app"},
							{Name: "MONGO_URI", Value: "mongodb://mongo.prod.example.com:27017/app"},
							{Name: "MYSQL_URL", Value: "mysql://mysql.prod.example.com/shop"},
							{Name: "SQLSERVER_CONNECTION_STRING", Value: "Server=tcp:sql.prod.example.com,1433;Database=app;Password=x"},
							{Name: "REDIS_URL", Value: "redis://cache.prod.example.com:6379/0"},
							{
								Name: "MONGO_PASSWORD",
								ValueFrom: &corev1.EnvVarSource{
									SecretKeyRef: &corev1.SecretKeySelector{
										LocalObjectReference: corev1.LocalObjectReference{Name: "db"},
										Key:                  "MONGO_PASSWORD",
									},
								},
							},
						},
					}},
				},
			},
		}},
	}
	if err := eng.Run(context.Background(), fd); err != nil {
		t.Fatalf("run: %v", err)
	}
	wid := model.WorkloadID("tenant-a", "cluster-a", "application", "Deployment", "shop")
	deps, err := st.ListWorkloadDependencies(wid)
	if err != nil {
		t.Fatal(err)
	}
	byHost := map[string]model.Endpoint{}
	for _, d := range deps {
		ep, ok := d.Target.(model.Endpoint)
		if !ok {
			continue
		}
		byHost[ep.Hostname] = ep
	}
	want := map[string]string{
		"pg.prod.example.com":    "postgresql",
		"mongo.prod.example.com": "mongodb",
		"mysql.prod.example.com": "mysql",
		"sql.prod.example.com":   "sqlserver",
		"cache.prod.example.com": "redis",
	}
	for host, kind := range want {
		ep, ok := byHost[host]
		if !ok {
			t.Fatalf("missing endpoint %s in %#v", host, byHost)
		}
		if ep.Type != kind && ep.Provider != kind {
			t.Fatalf("%s: type=%q provider=%q want %q", host, ep.Type, ep.Provider, kind)
		}
	}
	refs, _ := st.ListSecretReferences(wid)
	if len(refs) != 1 || refs[0].KeyName != "MONGO_PASSWORD" {
		t.Fatalf("expected MONGO_PASSWORD secret ref metadata, got %+v", refs)
	}
}

func TestSecretReferenceWithoutValue(t *testing.T) {
	t.Parallel()
	st := openTestStore(t)
	eng := Engine{Store: st, TenantID: "tenant-a", ClusterID: "cluster-a", ClusterName: "cluster-a"}

	fd := &fakeDiscoverer{
		workloads: []k8s.WorkloadRecord{{
			Namespace: "application",
			Kind:      "Deployment",
			Name:      "api-workload",
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Env: []corev1.EnvVar{{
							Name: "DB_PASSWORD",
							ValueFrom: &corev1.EnvVarSource{
								SecretKeyRef: &corev1.SecretKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: "db-secret"},
									Key:                  "password",
								},
							},
						}},
					}},
				},
			},
		}},
	}

	if err := eng.Run(context.Background(), fd); err != nil {
		t.Fatalf("run: %v", err)
	}
	wid := model.WorkloadID("tenant-a", "cluster-a", "application", "Deployment", "api-workload")
	refs, err := st.ListSecretReferences(wid)
	if err != nil || len(refs) != 1 {
		t.Fatalf("expected secret reference metadata")
	}
	deps, _ := st.ListWorkloadDependencies(wid)
	if len(deps) != 0 {
		t.Fatalf("secret ref alone must not create endpoint dependency")
	}
}

func TestCSIMountStorageEvidence(t *testing.T) {
	t.Parallel()
	st := openTestStore(t)
	eng := Engine{Store: st, TenantID: "tenant-a", ClusterID: "cluster-a", ClusterName: "cluster-a"}

	fd := &fakeDiscoverer{
		workloads: []k8s.WorkloadRecord{{
			Namespace: "application",
			Kind:      "Deployment",
			Name:      "api-workload",
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					Volumes: []corev1.Volume{{
						Name: "data",
						VolumeSource: corev1.VolumeSource{
							PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "data-pvc"},
						},
					}},
					Containers: []corev1.Container{{
						Name: "app",
						VolumeMounts: []corev1.VolumeMount{{Name: "data", MountPath: "/data"}},
					}},
				},
			},
		}},
		pvcs: map[string]string{"application/data-pvc": "pv-1"},
		pvs: map[string]pvInfo{
			"pv-1": {
				driver: "disk.csi.azure.com",
				handle: "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Compute/disks/disk1",
			},
		},
	}

	if err := eng.Run(context.Background(), fd); err != nil {
		t.Fatalf("run: %v", err)
	}
	wid := model.WorkloadID("tenant-a", "cluster-a", "application", "Deployment", "api-workload")
	deps, err := st.ListWorkloadDependencies(wid)
	if err != nil || len(deps) != 1 {
		t.Fatalf("expected storage dependency")
	}
	if deps[0].Evidence[0].Type != model.EvidenceStorageMounted {
		t.Fatalf("expected storage-mounted evidence")
	}
}

func TestDeletedWorkloadMarkedInactive(t *testing.T) {
	t.Parallel()
	st := openTestStore(t)
	eng := Engine{Store: st, TenantID: "tenant-a", ClusterID: "cluster-a", ClusterName: "cluster-a"}

	fd := &fakeDiscoverer{
		workloads: []k8s.WorkloadRecord{{
			Namespace: "application",
			Kind:      "Deployment",
			Name:      "gone-workload",
			Template:  corev1.PodTemplateSpec{},
		}},
	}
	if err := eng.Run(context.Background(), fd); err != nil {
		t.Fatalf("first run: %v", err)
	}

	fd.workloads = nil
	if err := eng.Run(context.Background(), fd); err != nil {
		t.Fatalf("second run: %v", err)
	}

	wid := model.WorkloadID("tenant-a", "cluster-a", "application", "Deployment", "gone-workload")
	w, err := st.GetWorkload(wid)
	if err != nil {
		t.Fatalf("workload should remain in store: %v", err)
	}
	if w.Active {
		t.Fatalf("workload should be inactive")
	}
	if w.DeletedAt == nil {
		t.Fatalf("deletion timestamp expected")
	}
}

func openTestStore(t *testing.T) *store.SQLiteStore {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}
