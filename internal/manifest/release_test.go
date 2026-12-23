package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestPrepareFileAddsReleaseAfterTemplateToSelectedService(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	source := filepath.Join(dir, "source.yaml")
	output := filepath.Join(dir, "output.yaml")
	mustWrite(t, source, `services:
  api:
    image: registry.example/api:{{ .Tag }}
    x-existing:
      enabled: true
    x-swarm-deploy-release:
      source: old
      legacy: keep-me-out
  worker:
    image: registry.example/worker:v1
`)
	body := "## Что изменилось\n\n- [Ссылка](https://example.com)\n- Unicode: 🚀\n\n```sh\necho `safe` \"${VARIABLE}\" '{{ template }}' ':' '#'\n```"

	require.NoError(t, PrepareFile(source, output, PrepareOptions{
		Template: TemplateOptions{Enabled: true, WorkspaceRoot: dir, Tag: "1.42.0"},
		Render: RenderOptions{
			SourceRepositoryURL: "https://github.com/GreenPeople1/API.git",
			Release: ReleaseOptions{
				Service: "api",
				Body:    body,
				Author:  "artem",
				Tag:     "1.42.0",
			},
		},
	}))

	data, err := os.ReadFile(output)
	require.NoError(t, err)
	content := string(data)
	assert.Contains(t, content, "body: |-")
	assert.Less(t, strings.Index(content, "source: github"), strings.Index(content, "external_id: greenpeople1/api@1.42.0"))
	assert.Less(t, strings.Index(content, "external_id: greenpeople1/api@1.42.0"), strings.Index(content, "author: artem"))
	assert.Less(t, strings.Index(content, "author: artem"), strings.Index(content, "body: |-"))

	document := decodeYAMLMap(t, data)
	services := document["services"].(map[string]any)
	api := services["api"].(map[string]any)
	assert.Equal(t, "registry.example/api:1.42.0", api["image"])
	assert.Equal(t, map[string]any{"enabled": true}, api["x-existing"])
	release := api[ReleaseExtension].(map[string]any)
	assert.Equal(t, map[string]any{
		"source":      "github",
		"external_id": "greenpeople1/api@1.42.0",
		"author":      "artem",
		"body":        body,
	}, release)
	assert.NotContains(t, release, "legacy")
	assert.NotContains(t, services["worker"].(map[string]any), ReleaseExtension)
}

func TestRenderFileReleaseValidation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		repository string
		release    ReleaseOptions
		message    string
	}{
		{
			name:       "missing service",
			repository: "https://github.com/acme/api",
			release:    ReleaseOptions{Body: "notes", Author: "artem", Tag: "v1"},
			message:    "--release-service is required",
		},
		{
			name:       "missing body",
			repository: "https://github.com/acme/api",
			release:    ReleaseOptions{Service: "api", Author: "artem", Tag: "v1"},
			message:    "--release-body is required",
		},
		{
			name:       "missing author",
			repository: "https://github.com/acme/api",
			release:    ReleaseOptions{Service: "api", Body: "notes", Tag: "v1"},
			message:    "--release-author is required",
		},
		{
			name:       "missing tag",
			repository: "https://github.com/acme/api",
			release:    ReleaseOptions{Service: "api", Body: "notes", Author: "artem"},
			message:    "--tag is required",
		},
		{
			name:    "missing repository",
			release: ReleaseOptions{Service: "api", Body: "notes", Author: "artem", Tag: "v1"},
			message: "--source-repository-url is required",
		},
		{
			name:       "invalid service name",
			repository: "https://github.com/acme/api",
			release:    ReleaseOptions{Service: "api/other", Body: "notes", Author: "artem", Tag: "v1"},
			message:    "invalid --release-service",
		},
		{
			name:       "unsupported repository",
			repository: "https://gitlab.com/acme/api",
			release:    ReleaseOptions{Service: "api", Body: "notes", Author: "artem", Tag: "v1"},
			message:    "repository host must be github.com",
		},
		{
			name:       "invalid repository path",
			repository: "https://github.com/acme/api/extra",
			release:    ReleaseOptions{Service: "api", Body: "notes", Author: "artem", Tag: "v1"},
			message:    "repository path must be owner/repository",
		},
		{
			name:       "repository credentials",
			repository: "https://user:secret@github.com/acme/api",
			release:    ReleaseOptions{Service: "api", Body: "notes", Author: "artem", Tag: "v1"},
			message:    "must not contain credentials",
		},
		{
			name:       "repository query",
			repository: "https://github.com/acme/api?token=secret",
			release:    ReleaseOptions{Service: "api", Body: "notes", Author: "artem", Tag: "v1"},
			message:    "must not contain a query or fragment",
		},
		{
			name:       "invalid body utf8",
			repository: "https://github.com/acme/api",
			release:    ReleaseOptions{Service: "api", Body: string([]byte{0xff}), Author: "artem", Tag: "v1"},
			message:    "--release-body must be valid UTF-8",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			source := filepath.Join(dir, "source.yaml")
			mustWrite(t, source, "services:\n  api: {}\n")
			err := RenderFile(source, filepath.Join(dir, "output.yaml"), RenderOptions{
				SourceRepositoryURL: test.repository,
				Release:             test.release,
			})
			require.Error(t, err)
			assert.Contains(t, err.Error(), test.message)
		})
	}
}

func TestRenderFileRejectsUnknownReleaseService(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	source := filepath.Join(dir, "source.yaml")
	mustWrite(t, source, "services:\n  api: {}\n")
	err := RenderFile(source, filepath.Join(dir, "output.yaml"), RenderOptions{
		SourceRepositoryURL: "https://github.com/acme/api",
		Release: ReleaseOptions{
			Service: "worker",
			Body:    "notes",
			Author:  "artem",
			Tag:     "v1",
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `--release-service "worker" does not exist`)
}

func TestRenderFileRejectsOversizedReleaseBodyWithoutTruncation(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	source := filepath.Join(dir, "source.yaml")
	mustWrite(t, source, "services:\n  api: {}\n")
	body := strings.Repeat("🚀", MaxReleaseBodyBytes/len("🚀")+1)
	err := RenderFile(source, filepath.Join(dir, "output.yaml"), RenderOptions{
		SourceRepositoryURL: "https://github.com/acme/api",
		Release: ReleaseOptions{
			Service: "api",
			Body:    body,
			Author:  "artem",
			Tag:     "v1",
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "maximum is 262144 bytes")
	assert.NoFileExists(t, filepath.Join(dir, "output.yaml"))
}

func TestRevisionOnlyAppliesToConfiguredReleases(t *testing.T) {
	opts := ReleaseOptions{Revision: strings.Repeat("a", MaxReleaseRevisionRunes+1)}
	assert.False(t, opts.Configured())
	require.NoError(t, opts.Validate(""))
	opts.Service, opts.Author, opts.Body, opts.Tag = "api", "ci", "notes", "v1"
	require.ErrorContains(t, opts.Validate("https://github.com/acme/api"), "--source-revision")
}

func TestPrepareFileWithEmptyReleaseOptionsKeepsExistingBehavior(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	source := filepath.Join(dir, "source.yaml")
	baseline := filepath.Join(dir, "baseline.yaml")
	withEmptyRelease := filepath.Join(dir, "with-empty-release.yaml")
	mustWrite(t, source, "services: {api: {image: registry.example/api:v1}}\n")

	require.NoError(t, PrepareFile(source, baseline, PrepareOptions{}))
	require.NoError(t, PrepareFile(source, withEmptyRelease, PrepareOptions{
		Render: RenderOptions{Release: ReleaseOptions{}},
	}))
	baselineData, err := os.ReadFile(baseline)
	require.NoError(t, err)
	withEmptyReleaseData, err := os.ReadFile(withEmptyRelease)
	require.NoError(t, err)
	assert.Equal(t, baselineData, withEmptyReleaseData)
}

func TestGitHubRepositoryIdentityIsStable(t *testing.T) {
	t.Parallel()

	for _, repositoryURL := range []string{
		"https://github.com/GreenPeople1/API.git",
		"https://github.com/greenpeople1/api",
		"ssh://git@github.com/GREENPEOPLE1/API.git",
		"git@github.com:GreenPeople1/API.git",
		"git@github.com:GreenPeople1/API.GIT",
	} {
		identity, err := githubRepositoryIdentity(repositoryURL)
		require.NoError(t, err)
		assert.Equal(t, "greenpeople1/api", identity)
	}
}

func decodeYAMLMap(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var value map[string]any
	require.NoError(t, yaml.Unmarshal(data, &value))
	return value
}
