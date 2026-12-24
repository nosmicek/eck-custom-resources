package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"text/template"
	"time"

	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/yaml"
)

const (
	runOperatorEnv = "TEST_RUN_OPERATOR"
	chartRole      = "charts/eck-custom-resources-operator/templates/role.yaml"
	crdDir         = "config/crd/bases"

	operatorConfig = `
manager:
  health:
    healthProbeBindAddress: "0"
  metrics:
    bindAddress: "0"
  leaderElection:
    leaderElect: true
    resourceName: startup-test
    resourceNamespace: default
`
)

// The operator calls os.Exit, so the startup test runs it as a child process of the test binary.
func TestMain(m *testing.M) {
	if os.Getenv(runOperatorEnv) != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func renderChartRole(t *testing.T) *rbacv1.ClusterRole {
	t.Helper()
	tmpl, err := template.New(filepath.Base(chartRole)).
		Funcs(template.FuncMap{"include": func(string, any) string { return "operator" }}).
		ParseFiles(chartRole)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	values := map[string]any{"Values": map[string]any{"clusterRole": map[string]any{"create": true}}}
	if err := tmpl.Execute(&out, values); err != nil {
		t.Fatal(err)
	}
	role := &rbacv1.ClusterRole{}
	if err := yaml.UnmarshalStrict(out.Bytes(), role); err != nil {
		t.Fatal(err)
	}
	return role
}

func TestOperatorStartsWithChartPermissions(t *testing.T) {
	ctx := context.Background()
	testEnv := &envtest.Environment{CRDDirectoryPaths: []string{crdDir}, ErrorIfCRDPathMissing: true}
	cfg, err := testEnv.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = testEnv.Stop() })

	admin, err := client.New(cfg, client.Options{})
	if err != nil {
		t.Fatal(err)
	}
	role := renderChartRole(t)
	if err := admin.Create(ctx, role); err != nil {
		t.Fatal(err)
	}
	if err := admin.Create(ctx, &rbacv1.ClusterRoleBinding{
		ObjectMeta: metav1.ObjectMeta{Name: role.Name},
		RoleRef:    rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "ClusterRole", Name: role.Name},
		Subjects:   []rbacv1.Subject{{APIGroup: rbacv1.GroupName, Kind: rbacv1.GroupKind, Name: "operator"}},
	}); err != nil {
		t.Fatal(err)
	}
	user, err := testEnv.AddUser(envtest.User{Name: "operator", Groups: []string{"operator"}}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	kubeconfig, err := user.KubeConfig()
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	kubeconfigFile, configFile := filepath.Join(dir, "kubeconfig"), filepath.Join(dir, "config.yaml")
	for file, content := range map[string][]byte{kubeconfigFile: kubeconfig, configFile: []byte(operatorConfig)} {
		if err := os.WriteFile(file, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	crds, err := filepath.Glob(filepath.Join(crdDir, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	// ElasticsearchInstance and KibanaInstance have no controller.
	controllers := len(crds) - 2

	logs := &syncBuffer{}
	cmd := exec.Command(os.Args[0], "--config", configFile)
	cmd.Env = append(os.Environ(), runOperatorEnv+"=1", "KUBECONFIG="+kubeconfigFile)
	cmd.Stdout, cmd.Stderr = logs, logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })

	timeout := time.After(60 * time.Second)
	for {
		if out := logs.String(); strings.Contains(out, "is forbidden") {
			t.Fatalf("the chart role lacks permissions:\n%s", out)
		} else if strings.Count(out, "Starting workers") == controllers {
			return
		}
		select {
		case err := <-exited:
			t.Fatalf("operator exited: %v\n%s", err, logs.String())
		case <-timeout:
			t.Fatalf("not all %d controllers started:\n%s", controllers, logs.String())
		case <-time.After(200 * time.Millisecond):
		}
	}
}
