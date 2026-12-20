// Package ingress prepares the nginx configuration for a pending GitOps commit.
package ingress

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const generated = "nginx.generated.conf"

// Prepare generates routes from the updated checkout, tests them with the deployed
// nginx image, and returns the repository-relative file to stage alongside Compose.
func Prepare(repoDir, dir string) (string, error) {
	dir = filepath.Clean(dir)
	if !filepath.IsLocal(dir) || dir == ".git" || strings.HasPrefix(dir, ".git/") {
		return "", fmt.Errorf("ingress directory must be inside the target repository")
	}
	repo, err := os.OpenRoot(repoDir)
	if err != nil {
		return "", err
	}
	defer func() { _ = repo.Close() }()

	compose, err := repo.ReadFile(filepath.Join(dir, "docker-compose.yaml"))
	if err != nil {
		return "", err
	}
	nginx, exporter, err := proxyServices(compose)
	if err != nil {
		return "", fmt.Errorf("read ingress Compose: %w", err)
	}
	bootstrap, err := repo.ReadFile(filepath.Join(dir, "nginx.conf"))
	if err != nil {
		return "", err
	}

	// Only stdout carries the config. Docker pull progress and diagnostics go to stderr.
	config, err := docker("--volume", repoDir+":/repo:ro", "--workdir", "/repo",
		"--", exporter.Image, "nginx", "generate", "--stacks", "stacks.yaml",
		"--template", filepath.Join(dir, "nginx.conf.tmpl"))
	if err != nil {
		return "", fmt.Errorf("ingress-gen nginx generate: %w", err)
	}
	if len(bytes.TrimSpace(config)) == 0 {
		return "", errors.New("ingress-gen returned an empty configuration")
	}
	if err := validate(nginx.Image, bootstrap, config, exporter.Secrets); err != nil {
		return "", fmt.Errorf("nginx -t: %w", err)
	}

	output := filepath.Join(dir, generated)
	if info, err := repo.Lstat(output); err == nil && !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s must be a regular file", output)
	} else if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if err := repo.WriteFile(output, config, 0o644); err != nil {
		return "", err
	}
	return output, nil
}

type service struct {
	Image   string
	Configs []mount
	Secrets []mount
}

type mount struct {
	Source string
	Target string
}

func (m *mount) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		m.Source = node.Value
		return nil
	}
	type fields mount
	return node.Decode((*fields)(m))
}

// The config mount destinations identify the services regardless of their names.
func proxyServices(data []byte) (service, service, error) {
	var compose struct {
		Services map[string]service
		Configs  map[string]struct{ File string }
	}
	if err := yaml.Unmarshal(data, &compose); err != nil {
		return service{}, service{}, err
	}
	const bootstrap = "/etc/nginx/nginx.conf"
	const routes = "/input/" + generated
	byTarget := make(map[string]service)
	for _, svc := range compose.Services {
		for _, cfg := range svc.Configs {
			if cfg.Target != bootstrap && cfg.Target != routes {
				continue
			}
			if _, found := byTarget[cfg.Target]; found {
				return service{}, service{}, fmt.Errorf("multiple configs mounted at %s", cfg.Target)
			}
			if file := compose.Configs[cfg.Source].File; filepath.Clean(file) != filepath.Base(cfg.Target) {
				return service{}, service{}, fmt.Errorf("config %q must use file %s", cfg.Source, filepath.Base(cfg.Target))
			}
			byTarget[cfg.Target] = svc
		}
	}
	for _, target := range []string{bootstrap, routes} {
		if image := byTarget[target].Image; image == "" || strings.Contains(image, "$") {
			return service{}, service{}, fmt.Errorf("expected a service with a literal image and config target %s", target)
		}
	}
	return byTarget[bootstrap], byTarget[routes], nil
}

func validate(image string, bootstrap, config []byte, secrets []mount) error {
	dir, err := os.MkdirTemp("", "manifest-repo-nginx-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	main := filepath.Join(dir, "nginx.conf")
	if err := os.WriteFile(main, bootstrap, 0o600); err != nil {
		return err
	}
	current := filepath.Join(dir, "current")
	if err := os.Mkdir(current, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(current, generated), config, 0o600); err != nil {
		return err
	}
	if err := writeTestCertificates(current, secrets); err != nil {
		return err
	}
	// -T lets us verify that the bootstrap actually included the candidate fragment.
	dump, err := docker("--volume", main+":/etc/nginx/nginx.conf:ro",
		"--volume", current+":/runtime/current:ro", "--entrypoint", "nginx", "--", image, "-t", "-T")
	if err != nil {
		return err
	}
	if !bytes.Contains(dump, config) {
		return errors.New("nginx.conf did not load /runtime/current/" + generated)
	}
	return nil
}

func docker(args ...string) ([]byte, error) {
	cmd := exec.Command("docker", append([]string{"run", "--rm", "--network", "none"}, args...)...)
	out, err := cmd.Output()
	var failure *exec.ExitError
	if errors.As(err, &failure) {
		return nil, fmt.Errorf("%w: %s", err, bytes.TrimSpace(failure.Stderr))
	}
	return out, err
}
