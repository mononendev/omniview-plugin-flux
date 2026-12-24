package flux

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"

	"github.com/omniviewdev/plugin-sdk/pkg/link"
	"github.com/omniviewdev/plugin-sdk/pkg/types"
	sdkutils "github.com/omniviewdev/plugin-sdk/pkg/utils"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/mononendev/omniview-plugin-flux/pkg/connid"
)

// SettingKubeconfigs is the setting that lists the kubeconfig files whose contexts become connections. It has
// the same id, label, default and discovery effect as the Kubernetes plugin's setting, so that one list of files
// gives both plugins the same clusters.
const SettingKubeconfigs = "kubeconfigs"

// kubeconfigIdentity returns the locator of the kubeconfig file at path: its cleaned absolute path, with no symlink
// resolved, folded as connid.FileLocator says for the operating system.
//
// Adapted from kubeconfigIdentity in omniview-plugin-kubernetes, pkg/plugin/resource/connection_inventory.go
// (Apache-2.0). Flux needs no second identity for de-duplicating files: it skips a context whose id it already has.
func kubeconfigIdentity(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return connid.FileLocator(filepath.Clean(abs), runtime.GOOS), nil
}

// connectionsFromKubeconfig reads one kubeconfig file: one connection for each of its contexts, sorted by name.
func connectionsFromKubeconfig(kubeconfigPath string) ([]types.Connection, error) {
	expanded, err := sdkutils.ExpandTilde(kubeconfigPath)
	if err != nil {
		return nil, err
	}
	config, err := clientcmd.LoadFromFile(expanded)
	if err != nil {
		return nil, fmt.Errorf("load kubeconfig: %w", err)
	}
	locator, err := kubeconfigIdentity(expanded)
	if err != nil {
		return nil, fmt.Errorf("identify kubeconfig: %w", err)
	}
	dir := filepath.Dir(expanded)
	keysOf := make(map[string][]link.ConnectionKey, len(config.Clusters))
	connections := make([]types.Connection, 0, len(config.Contexts))
	for contextName, context := range config.Contexts {
		if context == nil {
			continue
		}
		keys, read := keysOf[context.Cluster]
		if !read {
			keys, _ = connectionKeysOf(dir, config.Clusters[context.Cluster])
			keysOf[context.Cluster] = keys
		}
		connections = append(connections, types.Connection{
			ID:   connid.ID(connid.KindFile, locator, contextName),
			Name: contextName,
			Data: map[string]any{
				"kubeconfig":          expanded,
				connid.DataKeyContext: contextName,
			},
			Keys: slices.Clone(keys),
		})
	}
	sort.Slice(connections, func(i, j int) bool {
		if connections[i].Name != connections[j].Name {
			return connections[i].Name < connections[j].Name
		}
		return connections[i].ID < connections[j].ID
	})
	return connections, nil
}

// loadConnections reads every configured kubeconfig. A file that cannot be read is logged and skipped, and the other
// files still load. A context that two files both define under one id is kept once.
func loadConnections(ctx context.Context, paths []string) []types.Connection {
	var all []types.Connection
	seen := map[string]bool{}
	for _, path := range paths {
		connections, err := connectionsFromKubeconfig(path)
		if err != nil {
			fluxLog().Warnw(ctx, "kubeconfig skipped", "error", err.Error())
			continue
		}
		for _, connection := range connections {
			if seen[connection.ID] {
				continue
			}
			seen[connection.ID] = true
			all = append(all, connection)
		}
	}
	return all
}

// The keys a connection holds before it connects. A cluster entry of a kubeconfig states the origin of its API
// server and the certificate authority that signs it; the host joins connections that state the same pair, so a
// Flux connection and a Kubernetes connection to one cluster are one cluster. A key is an address or a hash of a
// public key, never a credential.
//
// Adapted from connectionKeysOf, connectionKey, authorityOf and readAuthorityFile in omniview-plugin-kubernetes,
// pkg/plugin/resource/connection_keys.go (Apache-2.0). The two must agree byte for byte.

// connectionKeysOf is what a cluster entry states of its cluster, as keys: the origin of the server, then the public
// key of each certificate of the authority, sorted. Its second result is how many keys were left out.
func connectionKeysOf(kubeconfigDir string, cluster *clientcmdapi.Cluster) ([]link.ConnectionKey, int) {
	if cluster == nil {
		return nil, 0
	}
	table := link.Core()
	origin, _ := table.Lookup(link.KindHTTPOrigin)
	spki, _ := table.Lookup(link.KindX509SPKI)

	var keys []link.ConnectionKey
	left := 0
	if cluster.Server != "" {
		if key, ok := connectionKey(origin, cluster.Server); ok {
			keys = append(keys, key)
		} else {
			left++
		}
	}
	if cluster.InsecureSkipTLSVerify {
		return keys, left
	}
	for _, digest := range link.SPKIDigests(authorityOf(kubeconfigDir, cluster)) {
		if key, ok := connectionKey(spki, digest); ok && len(keys) < link.MaxConnectionKeys {
			keys = append(keys, key)
		} else {
			left++
		}
	}
	return keys, left
}

func connectionKey(kind link.Kind, value string) (link.ConnectionKey, bool) {
	written, ok := kind.Normalize(value)
	if !ok {
		return link.ConnectionKey{}, false
	}
	return link.ConnectionKey{Kind: kind.Name, Value: written}, true
}

func authorityOf(kubeconfigDir string, cluster *clientcmdapi.Cluster) []byte {
	if len(cluster.CertificateAuthorityData) > 0 {
		return cluster.CertificateAuthorityData
	}
	file := cluster.CertificateAuthority
	if file == "" {
		return nil
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(kubeconfigDir, file)
	}
	return readAuthorityFile(file)
}

func readAuthorityFile(path string) []byte {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, link.MaxSPKIBundleBytes+1))
	if err != nil {
		return nil
	}
	return data
}
