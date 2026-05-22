package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

type cfg struct {
	storageAccount   string
	storageKey       string
	containerName    string
	mountPath        string
	pvcName          string
	pvcNamespace     string
	storageSize      string
	storageClassName string
	nodeName         string
	reconcileEvery   time.Duration
	healthPort       string
}

func loadConfig() (*cfg, error) {
	env := func(key, def string) string {
		if v := os.Getenv(key); v != "" {
			return v
		}
		return def
	}

	c := &cfg{
		storageAccount:   os.Getenv("STORAGE_ACCOUNT_NAME"),
		storageKey:       os.Getenv("STORAGE_ACCOUNT_KEY"),
		containerName:    os.Getenv("CONTAINER_NAME"),
		nodeName:         os.Getenv("NODE_NAME"),
		mountPath:        env("MOUNT_PATH", "/mnt/azure-models"),
		pvcName:          env("PVC_NAME", "edge-blob-pvc"),
		pvcNamespace:     env("PVC_NAMESPACE", "production"),
		storageSize:      env("PV_STORAGE_SIZE", "500Gi"),
		storageClassName: env("STORAGE_CLASS_NAME", "omni-local-storage"),
		healthPort:       env("HEALTH_PORT", "8080"),
	}

	d, err := time.ParseDuration(env("RECONCILE_INTERVAL", "30s"))
	if err != nil {
		return nil, fmt.Errorf("invalid RECONCILE_INTERVAL: %w", err)
	}
	c.reconcileEvery = d

	var missing []string
	for _, f := range []struct{ n, v string }{
		{"STORAGE_ACCOUNT_NAME", c.storageAccount},
		{"STORAGE_ACCOUNT_KEY", c.storageKey},
		{"CONTAINER_NAME", c.containerName},
		{"NODE_NAME", c.nodeName},
	} {
		if f.v == "" {
			missing = append(missing, f.n)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("missing required env vars: %s", strings.Join(missing, ", "))
	}
	if !filepath.IsAbs(c.mountPath) {
		return nil, fmt.Errorf("MOUNT_PATH must be absolute, got %q", c.mountPath)
	}
	return c, nil
}

func isMounted(mountPoint string) (bool, error) {
	f, err := os.Open("/proc/mounts")
	if err != nil {
		return false, fmt.Errorf("open /proc/mounts: %w", err)
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		fields := strings.Fields(s.Text())
		// fields: device mountpoint fstype options dump pass
		// blobfuse2 v2 registers device="blobfuse2" fstype="fuse".
		// Checking the device name avoids falsely matching a host disk that happens
		// to be mounted at the same path (e.g. /dev/nvme0n1p1 on AWS nodes).
		if len(fields) >= 3 && fields[0] == "blobfuse2" && fields[1] == mountPoint {
			return true, nil
		}
	}
	return false, s.Err()
}

// mount invokes blobfuse2. Credentials are written to a temp file so the
// account key never appears in process listings.
func mount(ctx context.Context, c *cfg) error {
	if err := os.MkdirAll(c.mountPath, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", c.mountPath, err)
	}
	if err := os.MkdirAll("/tmp/blobfuse2-cache", 0o755); err != nil {
		return fmt.Errorf("mkdir cache: %w", err)
	}

	cfgContent := fmt.Sprintf(`azstorage:
  account-name: %s
  account-key: %s
  container: %s
  mode: key
components:
  - libfuse
  - block_cache
  - attr_cache
  - azstorage
libfuse:
  allow-other: true
block_cache:
  path: /tmp/blobfuse2-cache
  block-size-mb: 16
  mem-size-mb: 512
`, c.storageAccount, c.storageKey, c.containerName)

	tmp, err := os.CreateTemp("", "blobfuse2-*.yaml")
	if err != nil {
		return fmt.Errorf("create blobfuse2 config: %w", err)
	}
	defer os.Remove(tmp.Name())

	if _, err := tmp.WriteString(cfgContent); err != nil {
		return fmt.Errorf("write blobfuse2 config: %w", err)
	}
	tmp.Close()

	cmd := exec.CommandContext(ctx, "blobfuse2", "mount", c.mountPath, "--config-file="+tmp.Name())
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("blobfuse2 mount: %w", err)
	}
	return nil
}

func unmount(mountPath string) {
	cmd := exec.Command("blobfuse2", "unmount", mountPath)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		log.Printf("unmount %s: %v", mountPath, err)
	}
}

func pvName(nodeName string) string {
	return "omni-blobfuse-pv-" + nodeName
}

func ensurePV(ctx context.Context, kube kubernetes.Interface, c *cfg) error {
	name := pvName(c.nodeName)
	if _, err := kube.CoreV1().PersistentVolumes().Get(ctx, name, metav1.GetOptions{}); err == nil {
		return nil
	} else if !k8serrors.IsNotFound(err) {
		return fmt.Errorf("get PV %s: %w", name, err)
	}

	qty := resource.MustParse(c.storageSize)
	pv := &corev1.PersistentVolume{
		ObjectMeta: metav1.ObjectMeta{
			Name:   name,
			Labels: map[string]string{"app.kubernetes.io/name": "omni-blobfuse-mounter"},
		},
		Spec: corev1.PersistentVolumeSpec{
			Capacity:                      corev1.ResourceList{corev1.ResourceStorage: qty},
			AccessModes:                   []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			PersistentVolumeReclaimPolicy: corev1.PersistentVolumeReclaimRetain,
			StorageClassName:              c.storageClassName,
			ClaimRef: &corev1.ObjectReference{
				Kind:      "PersistentVolumeClaim",
				Name:      c.pvcName,
				Namespace: c.pvcNamespace,
			},
			PersistentVolumeSource: corev1.PersistentVolumeSource{
				HostPath: &corev1.HostPathVolumeSource{Path: c.mountPath},
			},
			NodeAffinity: &corev1.VolumeNodeAffinity{
				Required: &corev1.NodeSelector{
					NodeSelectorTerms: []corev1.NodeSelectorTerm{{
						MatchExpressions: []corev1.NodeSelectorRequirement{{
							Key:      "kubernetes.io/hostname",
							Operator: corev1.NodeSelectorOpIn,
							Values:   []string{c.nodeName},
						}},
					}},
				},
			},
		},
	}
	if _, err := kube.CoreV1().PersistentVolumes().Create(ctx, pv, metav1.CreateOptions{}); err != nil && !k8serrors.IsAlreadyExists(err) {
		return fmt.Errorf("create PV %s: %w", name, err)
	}
	log.Printf("PV %s created (node=%s path=%s)", name, c.nodeName, c.mountPath)
	return nil
}

func ensurePVC(ctx context.Context, kube kubernetes.Interface, c *cfg) error {
	if _, err := kube.CoreV1().PersistentVolumeClaims(c.pvcNamespace).Get(ctx, c.pvcName, metav1.GetOptions{}); err == nil {
		return nil
	} else if !k8serrors.IsNotFound(err) {
		return fmt.Errorf("get PVC %s/%s: %w", c.pvcNamespace, c.pvcName, err)
	}

	qty := resource.MustParse(c.storageSize)
	sc := c.storageClassName
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      c.pvcName,
			Namespace: c.pvcNamespace,
			Labels:    map[string]string{"app.kubernetes.io/name": "omni-blobfuse-mounter"},
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			StorageClassName: &sc,
			VolumeName:       pvName(c.nodeName),
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceStorage: qty},
			},
		},
	}
	if _, err := kube.CoreV1().PersistentVolumeClaims(c.pvcNamespace).Create(ctx, pvc, metav1.CreateOptions{}); err != nil && !k8serrors.IsAlreadyExists(err) {
		return fmt.Errorf("create PVC %s/%s: %w", c.pvcNamespace, c.pvcName, err)
	}
	log.Printf("PVC %s/%s created (pv=%s)", c.pvcNamespace, c.pvcName, pvName(c.nodeName))
	return nil
}

// isMountedFn and mountFn are vars so tests can substitute fakes without
// restructuring the binary.
var isMountedFn = isMounted
var mountFn = mount

func reconcile(ctx context.Context, kube kubernetes.Interface, c *cfg) error {
	mounted, err := isMountedFn(c.mountPath)
	if err != nil {
		return fmt.Errorf("check mount: %w", err)
	}
	if !mounted {
		log.Printf("mounting blobfuse2 at %s...", c.mountPath)
		if err := mountFn(ctx, c); err != nil {
			return err
		}
		log.Printf("blobfuse2 mounted at %s", c.mountPath)
	}
	if err := ensurePV(ctx, kube, c); err != nil {
		return err
	}
	return ensurePVC(ctx, kube, c)
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)

	c, err := loadConfig()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	restCfg, err := rest.InClusterConfig()
	if err != nil {
		log.Fatalf("k8s in-cluster config: %v", err)
	}
	kube, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		log.Fatalf("k8s client: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var ready bool

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "ok")
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		if ready {
			fmt.Fprint(w, "ready")
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, "not ready")
	})
	go func() {
		log.Printf("health server on :%s", c.healthPort)
		if err := http.ListenAndServe(":"+c.healthPort, mux); err != nil {
			log.Printf("health server: %v", err)
		}
	}()

	if err := reconcile(ctx, kube, c); err != nil {
		log.Printf("initial reconcile: %v (will retry)", err)
	} else {
		ready = true
	}

	ticker := time.NewTicker(c.reconcileEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			log.Println("shutting down")
			unmount(c.mountPath)
			return
		case <-ticker.C:
			if err := reconcile(ctx, kube, c); err != nil {
				log.Printf("reconcile: %v", err)
				ready = false
			} else {
				ready = true
			}
		}
	}
}
