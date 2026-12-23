# CLI reference

From the [GitHub Releases](https://github.com/swarm-deploy/manifest-repo/releases) page, download `manifest-repo-linux-amd64` or `manifest-repo-linux-arm64` and the matching `SHA256SUMS` into an empty directory. Verify the download before making it executable.

```bash
sha256sum --check --ignore-missing SHA256SUMS &&
  install -Dm755 manifest-repo-linux-amd64 "$HOME/.local/bin/manifest-repo"
```

Use `manifest-repo-linux-arm64` in the install command on ARM64.

The CLI supports the same two-stage flow as the GitHub Action. `render` and `publish` use the same preparation, clone, merge or replace simulation, and semantic diff pipeline. Both print a v1 JSON result to stdout.

## `render`

`render` reads the current desired state and writes the simulated resulting manifest without committing or pushing:

```bash
manifest-repo render \
  --source deploy/prod.yaml \
  --output .manifest-repo/core.yaml \
  --repo example/manifests \
  --branch main \
  --stack core \
  --template \
  --tag 2026-09-29-a1b2c3d \
  --source-repository-url https://github.com/example/core \
  --source-revision a1b2c3d \
  --release-service api \
  --release-author artem \
  --release-body $'## What changed\n\n- Added the new API flow' \
  --global-env-files $'env/common.env\nenv/production.env' \
  --mode merge
```

Preparation order is:

1. optionally execute the whole source as a Go template;
2. add the source repository label when `--source-repository-url` is supplied;
3. prepend target-repository-relative `--global-env-files` to every source service;
4. add service-scoped release metadata when release inputs are supplied;
5. clone current desired state;
6. simulate merge or replacement;
7. calculate semantic changes;
8. write the resulting manifest and structured result.

`--global-env-files` accepts newline-delimited paths and may be repeated. Each path is resolved from the root of the target GitOps repository and written relative to the target Compose file. Global entries are added before existing service `env_file` entries, duplicates are skipped, and existing order is preserved. The files are not read, parsed, or expanded. Existing `environment` values and Init Jobs are unchanged.

Specify complete image references, including registry, image name, and tag, in the source Compose manifest. Service and Init Job images are preserved. Use `--template` to enable strict `text/template` processing; `--tag` supplies `{{ .Tag }}` and does not alter images by itself. It is optional unless release metadata is configured. `--workspace` selects the root used by `hashFiles`; it defaults to `GITHUB_WORKSPACE`, then the current directory.

```yaml
services:
  api:
    image: registry.example/api:{{ .Tag }}
    x-init-deploy-jobs:
      - name: migrate
        image: registry.example/api:{{ hashFiles "go.mod" "internal/**" }}-migrations-{{ hashFiles "migrations/**" "!migrations/testdata/**" }}
```

Template syntax errors and missing keys fail the operation before YAML parsing. `hashFiles` supports multiple ordered patterns, `**`, and `!` exclusions. It returns an empty string for no matches and rejects workspace traversal or symlink escapes.

### Release metadata

Release metadata is configured when any of these flags is supplied:

- `--release-service`: the single Compose service that owns the Release;
- `--release-body`: the final Markdown release notes;
- `--release-author`: the release author.

All three flags, `--tag`, and `--source-repository-url` are then required. The repository URL must identify a GitHub `owner/repository`; credentials, query, and fragment are rejected, while a trailing `.git` is removed from the generated identity. The selected service receives:

```yaml
x-swarm-deploy-release:
  source: github
  external_id: example/core@2026-09-29-a1b2c3d
  revision: a1b2c3d
  author: artem
  body: |-
    ## What changed

    - Added the new API flow
```

When supplied, `--source-revision` also sets the release's optional `revision` (up to 64 characters). It does not enable release rendering by itself.

One Release applies to one service. An existing release extension on that source service is replaced completely, while its other `x-*` extensions are preserved. The Markdown is inserted through the YAML AST after source template execution, so `{{ ... }}`, `${...}`, backticks, headings, code blocks, Unicode, and emoji remain literal content. The body is limited to 256 KiB; oversized input fails validation without truncation.

`manifest-repo` accepts only already-prepared notes. It does not generate notes, call the GitHub API, verify or create a GitHub Release, or fall back to commit history. Release body and author values are not exposed in structured-result details.

## `publish`

The one-step flow prepares and publishes a source manifest:

```bash
export MANIFEST_REPO_TOKEN=github_token

manifest-repo publish \
  --source deploy/prod.yaml \
  --repo example/manifests \
  --branch main \
  --stack core \
  --tag v1.42.0 \
  --source-repository-url https://github.com/example/core \
  --source-revision a1b2c3d \
  --release-service api \
  --release-author artem \
  --release-body $'## What changed\n\n- Added the new API flow' \
  --mode merge \
  --message "chore(gitops): sync core"
```

To publish output from a prior `render`, pass `--rendered`. Template, repository label, global environment file, and release metadata rendering are skipped even when their flags are also present:

```bash
manifest-repo publish \
  --source .manifest-repo/core.yaml \
  --rendered \
  --repo example/manifests \
  --branch main \
  --stack core \
  --mode merge \
  --message "chore(gitops): sync core"
```

In the two-stage flow, pass release flags only to `render`. The resulting service extension is already part of the rendered file; `publish --rendered` carries it through merge or replace without parsing or adding the release again. If release flags are nevertheless supplied to `publish --rendered`, they do not alter the rendered manifest.

After simulation, `publish` validates with `docker compose config`, commits when semantic changes exist, pushes, and returns the new desired-state revision. Use `--validate-compose=false` for a fixture or a target intentionally unsupported by the local Compose version.

The Git token is read from `MANIFEST_REPO_TOKEN` by default. `--token-env` selects another environment variable. HTTP credentials are passed with repository-scoped process-local Git configuration and are not embedded in the URL. SSH and local repositories receive no HTTP authorization header.

### Nginx ingress

Add `--ingress infra/reverse-proxy` to `manifest-repo publish` to include nginx routes in the same commit. Run the CLI on a host with a local Docker Engine. Include the application Compose file in the target repository's root `stacks.yaml`.

The ingress directory must contain `docker-compose.yaml`, `nginx.conf` and `nginx.conf.tmpl`. The publisher identifies the services by their Compose config targets. Use literal images or digests that the runner can pull.

| Config file | Container target | Image used for |
| --- | --- | --- |
| `nginx.conf` | `/etc/nginx/nginx.conf` | Testing the bootstrap with nginx |
| `nginx.generated.conf` | `/input/nginx.generated.conf` | Running the export service's ingress-gen image in generate mode |

The bootstrap must include `/runtime/current/nginx.generated.conf` inside `http`, for example with `include /runtime/current/*.conf;`. The publisher creates the generated file if needed. Only the export service's declared PEM targets receive temporary certificate and key pairs. For example, a secret with `target: default.pem` enables the default HTTPS alias. The test checks the configuration and alias bindings. Production certificates stay in Swarm.

`render` and unchanged manifests skip ingress. The JSON diff still describes the Compose changes. Disabling Compose validation does not disable the nginx test.

## Structured JSON

The result contains:

- `schema_version`: currently `v1`;
- `operation`: `render` or `publish`;
- `changed`: semantic change status;
- `stack` and repository-relative `target`;
- `changes`: stable ordered logical-object changes;
- source and desired-state provenance when available.

Logical object IDs use these forms:

```text
service/<name>
init-job/<service>/<name>
config/<name>
secret/<name>
network/<name>
volume/<name>
top-level/<name>
```

Top-level fields such as `name` and `x-*` have kind `top_level` and report a changed `value` field without exposing its contents in `details`.

`changed_fields` lists field names without values. `details.before` and `details.after` are emitted only for `image`, `replicas`, `ports`, and `constraints`. Release changes are reported as the service field `x-swarm-deploy-release`; its body and author are never included in details. Sensitive values such as environment variables, secrets, and config contents are not emitted.

When `GITHUB_OUTPUT` is available, the CLI uses `github.com/ci-space/github-output` to write `result`, `changed`, `rendered-manifest`, and `revision` outputs.

## `merge`

`merge` remains a local low-level command:

```bash
manifest-repo merge \
  --source /tmp/deploy-prod.yaml \
  --target applications/core.yaml \
  --mode merge
```

In `merge` mode, source entries replace or add complete objects in `services`, `networks`, `volumes`, `secrets`, and `configs`; unrelated target entries remain. `--mode replace` replaces the target file.
