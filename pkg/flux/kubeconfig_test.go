package flux

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mononendev/omniview-plugin-flux/pkg/connid"
)

const kubeconfigYAML = `apiVersion: v1
kind: Config
clusters:
- name: c1
  cluster:
    server: https://example.test:6443
    insecure-skip-tls-verify: true
contexts:
- name: prod
  context: {cluster: c1, user: u}
- name: Staging
  context: {cluster: c1, user: u}
users:
- name: u
  user: {token: secret-token}
`

func writeKubeconfig(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The id is the one the Kubernetes plugin gives the same context of the same file: the same function over the
// cleaned absolute path. The golden vectors of the function are in pkg/connid.
func TestConnectionIDsMatchTheKubernetesPlugin(t *testing.T) {
	path := writeKubeconfig(t, "config", kubeconfigYAML)
	connections, err := connectionsFromKubeconfig(path)
	if err != nil || len(connections) != 2 {
		t.Fatalf("connections=%d err=%v", len(connections), err)
	}
	abs, _ := filepath.Abs(path)
	locator := connid.FileLocator(filepath.Clean(abs), runtime.GOOS)
	byName := map[string]string{}
	for _, c := range connections {
		byName[c.Name] = c.ID
		if ctx, _ := connid.ContextFromData(c.Data); ctx != c.Name {
			t.Fatalf("context=%q name=%q", ctx, c.Name)
		}
	}
	if byName["prod"] != connid.ID(connid.KindFile, locator, "prod") || byName["Staging"] != connid.ID(connid.KindFile, locator, "Staging") {
		t.Fatalf("ids=%v", byName)
	}
	if !strings.HasPrefix(byName["Staging"], "staging-") {
		t.Fatalf("slug=%q", byName["Staging"])
	}
}

func TestConnectionKeysAreTheServerOrigin(t *testing.T) {
	path := writeKubeconfig(t, "config", kubeconfigYAML)
	connections, _ := connectionsFromKubeconfig(path)
	for _, c := range connections {
		if len(c.Keys) != 1 || c.Keys[0].Kind != "http.origin" || c.Keys[0].Value != "https://example.test:6443" {
			t.Fatalf("keys=%+v", c.Keys)
		}
	}
}

func TestUnreadableKubeconfigIsSkippedAndTheRestLoad(t *testing.T) {
	good := writeKubeconfig(t, "config", kubeconfigYAML)
	bad := writeKubeconfig(t, "broken", "not: [valid")
	connections := loadConnections(context.Background(), []string{filepath.Join(t.TempDir(), "missing"), bad, good})
	if len(connections) != 2 {
		t.Fatalf("connections=%d", len(connections))
	}
	if got := loadConnections(context.Background(), []string{good, good}); len(got) != 2 {
		t.Fatalf("the same file twice gave %d connections", len(got))
	}
}

func TestClientNeedsTheContextTheConnectionNames(t *testing.T) {
	path := writeKubeconfig(t, "config", kubeconfigYAML)
	connections, _ := connectionsFromKubeconfig(path)
	if _, err := createClient(connections[0]); err != nil {
		t.Fatal(err)
	}
	connections[0].Data = map[string]any{"kubeconfig": path}
	if _, err := createClient(connections[0]); err == nil {
		t.Fatal("a connection with no context made a client")
	}
}
