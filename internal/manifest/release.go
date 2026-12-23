package manifest

import (
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const (
	// ReleaseExtension is the service-scoped Compose extension consumed by swarm-deploy.
	ReleaseExtension = "x-swarm-deploy-release"
	// MaxReleaseRevisionRunes matches the Compose release descriptor limit.
	MaxReleaseRevisionRunes = 64
	// MaxReleaseBodyBytes limits persisted release Markdown without truncating it.
	MaxReleaseBodyBytes = 256 * 1024
)

// ReleaseOptions describes release metadata added to one source service.
type ReleaseOptions struct {
	Service string
	Body    string
	Author  string
	Tag     string
	// Revision is optional and does not enable release rendering on its own.
	Revision string
}

// Configured reports whether any public release input was supplied.
func (opts ReleaseOptions) Configured() bool {
	return opts.Service != "" || opts.Body != "" || opts.Author != ""
}

// Validate checks release inputs that do not depend on the prepared Compose document.
func (opts ReleaseOptions) Validate(repositoryURL string) error {
	_, err := opts.validate(repositoryURL)
	return err
}

func (opts ReleaseOptions) validate(repositoryURL string) (releaseDescriptor, error) {
	if !opts.Configured() {
		return releaseDescriptor{}, nil
	}

	required := []struct {
		name  string
		value string
	}{
		{name: "release-service", value: opts.Service},
		{name: "release-body", value: opts.Body},
		{name: "release-author", value: opts.Author},
		{name: "tag", value: opts.Tag},
		{name: "source-repository-url", value: repositoryURL},
	}
	for _, field := range required {
		if strings.TrimSpace(field.value) == "" {
			return releaseDescriptor{}, fmt.Errorf("--%s is required when release metadata is configured", field.name)
		}
	}

	service := strings.TrimSpace(opts.Service)
	if !validComposeServiceName(service) {
		return releaseDescriptor{}, fmt.Errorf("invalid --release-service %q: Compose service names may contain only letters, digits, dot, underscore, and hyphen", opts.Service)
	}
	if !utf8.ValidString(opts.Body) {
		return releaseDescriptor{}, fmt.Errorf("--release-body must be valid UTF-8")
	}
	if len(opts.Body) > MaxReleaseBodyBytes {
		return releaseDescriptor{}, fmt.Errorf("--release-body is %d bytes; maximum is %d bytes", len(opts.Body), MaxReleaseBodyBytes)
	}

	revision := strings.TrimSpace(opts.Revision)
	if !utf8.ValidString(revision) || utf8.RuneCountInString(revision) > MaxReleaseRevisionRunes {
		return releaseDescriptor{}, fmt.Errorf("--source-revision must be valid UTF-8 with at most %d characters", MaxReleaseRevisionRunes)
	}

	repository, err := githubRepositoryIdentity(repositoryURL)
	if err != nil {
		return releaseDescriptor{}, fmt.Errorf("invalid --source-repository-url for release metadata: %w", err)
	}
	return releaseDescriptor{
		service:    service,
		source:     "github",
		revision:   revision,
		externalID: repository + "@" + opts.Tag,
		author:     strings.TrimSpace(opts.Author),
		body:       opts.Body,
	}, nil
}

type releaseDescriptor struct {
	service    string
	source     string
	externalID string
	revision   string
	author     string
	body       string
}

func (descriptor releaseDescriptor) node() *yaml.Node {
	extension := mappingNode()
	mappingSet(extension, "source", scalarNode(descriptor.source))
	mappingSet(extension, "external_id", scalarNode(descriptor.externalID))
	if descriptor.revision != "" {
		mappingSet(extension, "revision", scalarNode(descriptor.revision))
	}
	mappingSet(extension, "author", scalarNode(descriptor.author))
	body := scalarNode(descriptor.body)
	body.Style = yaml.LiteralStyle
	mappingSet(extension, "body", body)
	return extension
}

func prepareReleaseBodyLiterals(doc *yaml.Node) bool {
	if doc == nil || doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return false
	}
	services, _, ok := mappingLookup(doc.Content[0], "services")
	if !ok || services.Kind != yaml.MappingNode {
		return false
	}
	found := false
	for index := 0; index+1 < len(services.Content); index += 2 {
		service := services.Content[index+1]
		extension, _, ok := mappingLookup(service, ReleaseExtension)
		if !ok || extension.Kind != yaml.MappingNode {
			continue
		}
		body, _, ok := mappingLookup(extension, "body")
		if !ok || body.Kind != yaml.ScalarNode || body.Tag != "!!str" {
			continue
		}
		body.Style = yaml.LiteralStyle
		found = true
	}
	return found
}

func validComposeServiceName(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || strings.ContainsRune("._-", r) {
			continue
		}
		return false
	}
	return true
}

func githubRepositoryIdentity(repositoryURL string) (string, error) {
	raw := strings.TrimSpace(repositoryURL)
	if strings.HasPrefix(strings.ToLower(raw), "git@github.com:") {
		if strings.ContainsAny(raw, "?#") {
			return "", fmt.Errorf("repository URL must not contain a query or fragment")
		}
		return normalizeGitHubRepository(raw[len("git@github.com:"):])
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("parse URL: %w", err)
	}
	if !strings.EqualFold(parsed.Hostname(), "github.com") {
		return "", fmt.Errorf("repository host must be github.com")
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		if parsed.User != nil {
			return "", fmt.Errorf("repository URL must not contain credentials")
		}
	case "ssh":
		if parsed.User != nil {
			password, hasPassword := parsed.User.Password()
			if parsed.User.Username() != "git" || hasPassword || password != "" {
				return "", fmt.Errorf("SSH repository URL must use the git user without credentials")
			}
		}
	default:
		return "", fmt.Errorf("unsupported GitHub repository URL scheme %q", parsed.Scheme)
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("repository URL must not contain a query or fragment")
	}
	return normalizeGitHubRepository(parsed.Path)
}

func normalizeGitHubRepository(path string) (string, error) {
	path = strings.Trim(strings.TrimSpace(path), "/")
	if strings.HasSuffix(strings.ToLower(path), ".git") {
		path = path[:len(path)-len(".git")]
	}
	parts := strings.Split(path, "/")
	if len(parts) != 2 || !validGitHubRepositoryPart(parts[0]) || !validGitHubRepositoryPart(parts[1]) {
		return "", fmt.Errorf("repository path must be owner/repository")
	}
	return strings.ToLower(parts[0]) + "/" + strings.ToLower(parts[1]), nil
}

func validGitHubRepositoryPart(value string) bool {
	if value == "" || value == "." || value == ".." {
		return false
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || strings.ContainsRune("._-", r) {
			continue
		}
		return false
	}
	return true
}
