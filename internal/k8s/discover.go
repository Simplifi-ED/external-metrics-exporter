package k8s

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

type WorkloadRecord struct {
	Namespace string
	Kind      string
	Name      string
	UID       string
	Owner     *OwnerRef
	Template  corev1.PodTemplateSpec
}

type PodRecord struct {
	Namespace   string
	Name        string
	UID         string
	Owner       OwnerRef
}

type Client struct {
	clientset *kubernetes.Clientset
}

func NewClient(kubeconfig string, inCluster bool) (*Client, error) {
	var cfg *rest.Config
	var err error
	switch {
	case inCluster:
		cfg, err = rest.InClusterConfig()
	case kubeconfig != "":
		cfg, err = clientcmd.BuildConfigFromFlags("", kubeconfig)
	default:
		home, _ := os.UserHomeDir()
		defaultPath := filepath.Join(home, ".kube", "config")
		cfg, err = clientcmd.BuildConfigFromFlags("", defaultPath)
	}
	if err != nil {
		return nil, fmt.Errorf("kubernetes config: %w", err)
	}
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("kubernetes client: %w", err)
	}
	return &Client{clientset: cs}, nil
}

func (c *Client) ListWorkloads(ctx context.Context) ([]WorkloadRecord, error) {
	var out []WorkloadRecord

	deps, err := c.clientset.AppsV1().Deployments(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	for _, item := range deps.Items {
		out = append(out, workloadFromMeta("Deployment", item.ObjectMeta, item.Spec.Template))
	}

	stss, err := c.clientset.AppsV1().StatefulSets(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	for _, item := range stss.Items {
		out = append(out, workloadFromMeta("StatefulSet", item.ObjectMeta, item.Spec.Template))
	}

	dss, err := c.clientset.AppsV1().DaemonSets(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	for _, item := range dss.Items {
		out = append(out, workloadFromMeta("DaemonSet", item.ObjectMeta, item.Spec.Template))
	}

	jobs, err := c.clientset.BatchV1().Jobs(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	for _, item := range jobs.Items {
		rec := workloadFromMeta("Job", item.ObjectMeta, item.Spec.Template)
		rec.Owner = ownerFromMeta(item.ObjectMeta)
		out = append(out, rec)
	}

	cronJobs, err := c.clientset.BatchV1().CronJobs(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	for _, item := range cronJobs.Items {
		out = append(out, workloadFromMeta("CronJob", item.ObjectMeta, item.Spec.JobTemplate.Spec.Template))
	}

	rss, err := c.clientset.AppsV1().ReplicaSets(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	for _, item := range rss.Items {
		rec := WorkloadRecord{
			Namespace: item.Namespace,
			Kind:      "ReplicaSet",
			Name:      item.Name,
			UID:       string(item.UID),
			Template:  item.Spec.Template,
		}
		rec.Owner = ownerFromMeta(item.ObjectMeta)
		out = append(out, rec)
	}

	return out, nil
}

func (c *Client) ListPods(ctx context.Context) ([]PodRecord, error) {
	pods, err := c.clientset.CoreV1().Pods(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	var out []PodRecord
	for _, item := range pods.Items {
		owner := directOwner(item.ObjectMeta)
		if owner == nil {
			continue
		}
		out = append(out, PodRecord{
			Namespace: item.Namespace,
			Name:      item.Name,
			UID:       string(item.UID),
			Owner:     *owner,
		})
	}
	return out, nil
}

func (c *Client) GetConfigMapData(namespace, name string) (map[string]string, error) {
	cm, err := c.clientset.CoreV1().ConfigMaps(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	return cm.Data, nil
}

func (c *Client) GetPVC(namespace, name string) (claimName, volumeName string, err error) {
	pvc, err := c.clientset.CoreV1().PersistentVolumeClaims(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		return "", "", err
	}
	if pvc.Spec.VolumeName == "" {
		return name, "", nil
	}
	return name, pvc.Spec.VolumeName, nil
}

func (c *Client) GetPV(volumeName string) (driver, volumeHandle string, err error) {
	pv, err := c.clientset.CoreV1().PersistentVolumes().Get(context.Background(), volumeName, metav1.GetOptions{})
	if err != nil {
		return "", "", err
	}
	if pv.Spec.CSI == nil {
		return "", "", fmt.Errorf("pv %s has no CSI source", volumeName)
	}
	return pv.Spec.CSI.Driver, pv.Spec.CSI.VolumeHandle, nil
}

func workloadFromMeta(kind string, meta metav1.ObjectMeta, template corev1.PodTemplateSpec) WorkloadRecord {
	return WorkloadRecord{
		Namespace: meta.Namespace,
		Kind:      kind,
		Name:      meta.Name,
		UID:       string(meta.UID),
		Template:  template,
	}
}

func ownerFromMeta(meta metav1.ObjectMeta) *OwnerRef {
	return directOwner(meta)
}

func directOwner(meta metav1.ObjectMeta) *OwnerRef {
	for _, ref := range meta.OwnerReferences {
		if ref.Controller != nil && *ref.Controller {
			return &OwnerRef{Kind: ref.Kind, Name: ref.Name, UID: string(ref.UID)}
		}
	}
	if len(meta.OwnerReferences) > 0 {
		ref := meta.OwnerReferences[0]
		return &OwnerRef{Kind: ref.Kind, Name: ref.Name, UID: string(ref.UID)}
	}
	return nil
}

func (c *Client) GetServiceAccount(namespace, name string) (map[string]string, error) {
	sa, err := c.clientset.CoreV1().ServiceAccounts(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	return sa.Annotations, nil
}

// Compile-time checks for analyzer interfaces.
var (
	_ ConfigMapGetter       = (*Client)(nil)
	_ VolumeGetter          = (*Client)(nil)
	_ ServiceAccountGetter  = (*Client)(nil)
)
