package ingress

import (
	"crypto/tls"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProxyServices(t *testing.T) {
	nginx, exporter, err := proxyServices([]byte(`
services:
  demo:
    image: nginx:alpine
    configs: [unrelated]
  proxy:
    image: nginx:1.31-alpine
    configs: [{source: main, target: /etc/nginx/nginx.conf}]
    secrets: [unused.pem]
  job:
    image: example/ingress-gen:v1
    configs: [{source: routes, target: /input/nginx.generated.conf}]
    secrets:
      - source: wildcard
        target: default.pem
      - internal.pem
      - source: metrics-token
configs:
  main: {file: nginx.conf}
  routes: {file: ./nginx.generated.conf}
`))
	require.NoError(t, err)
	require.Equal(t, "nginx:1.31-alpine", nginx.Image)
	require.Equal(t, "example/ingress-gen:v1", exporter.Image)

	dir := t.TempDir()
	require.NoError(t, writeTestCertificates(dir, exporter.Secrets))
	for _, name := range []string{"default.pem", "internal.pem"} {
		path := filepath.Join(dir, name)
		_, err := tls.LoadX509KeyPair(path, path)
		require.NoError(t, err)
	}
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 2)
}

func TestRejectInvalidInputs(t *testing.T) {
	for _, dir := range []string{"/tmp", "../proxy", ".git/config"} {
		_, err := Prepare(t.TempDir(), dir)
		require.ErrorContains(t, err, "inside the target repository")
	}
	for _, name := range []string{"../outside.pem", "/tmp/key.pem", ".pem"} {
		err := writeTestCertificates(t.TempDir(), []mount{{Target: name}})
		require.ErrorContains(t, err, "invalid exporter PEM target")
	}
	_, _, err := proxyServices([]byte("services: {}"))
	require.ErrorContains(t, err, "/etc/nginx/nginx.conf")
	_, _, err = proxyServices([]byte(`
services:
  proxy: &proxy
    image: nginx
    configs: [{source: main, target: /etc/nginx/nginx.conf}]
  other: *proxy
configs:
  main: {file: ./nginx.conf}
`))
	require.ErrorContains(t, err, "multiple configs")
}
