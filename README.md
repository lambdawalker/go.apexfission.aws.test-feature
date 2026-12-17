# AWS test feature

This repository exercises Infra Composer's named-deployment registry. It
contains a small Go greeting feature, an API Gateway test app, and a separate
shared environment directory. The app serves `GET /greeting?name=lion` and
`GET /health`. The directory lists deployed app URLs at `GET /v1/environments`
and authenticates publication and retirement through AWS IAM.

## Infra Composer version

This project uses [Composer revision `3933abb034d0`](https://github.com/lambdawalker/go.infra.composer/commit/3933abb034d0ecbfcaa6e3c467badd8292bb3d28).
The [wizard tool manifest](tools/deploy/go.mod) pins the CLI, Composer core,
and standard shared index to that commit. The [greeting infrastructure](infrastructure/go.mod)
pins the same core and index for its artifact reports and custom domains.
After pulling this update, restart the wizard using the launcher for your platform.
Run `./deploy.sh --help` or `.\deploy.bat --help` to check the installed toolchain
and build the pinned wizard locally.

## Resource ownership

The environment stack has two sibling Pulumi components. The artifact tree
and 3D topology show the same ownership boundaries.

| Component | Resources |
| --- | --- |
| `greeting` | The Lambda serving both endpoints, its execution role, logging policy, log group and invocation permissions |
| `test-app` | HTTP API, stage, access logs, integration, routes and optional certificate, domain mapping and DNS records |

The separate discovery stack uses Composer’s standard `shared-index`
component. These groups are logical containers. The existing endpoints,
stack outputs and Lambda package stay the same.

For an existing deployment, preview the index and environment against their
original stacks before applying. Each moved resource has a Pulumi alias for
its former stack-root identity. Stop and investigate any unexpected replacement
or deletion in the preview.

The wizard sets `ic:domain` to the configured base domain and `ic:environment` to the selected environment or `shared` for the index. The greeting stack uses `ic:owner=github.com/lambdawalker/go.apexfission.aws.test-feature`. The standard shared index uses `ic:owner=github.com/lambdawalker/go.infra.composer`. Taggable resources receive the provider defaults on apply. Artifact reports also carry declared ownership for children such as HTTP routes and integrations.

## Run the wizard

Install Go 1.27.3+, AWS CLI v2, and Pulumi CLI v3. Use an AWS SSO profile with
permission to manage the resources in the Pulumi projects. On macOS or Linux,
run `./deploy.sh --server`. On Windows, run `.\deploy.bat --server`.

The wizard saves a loopback port for this repository in
`~/.infra-composer/.ports/index.yaml`. Run the same command again from this
checkout to reopen the running wizard. If another process is using the saved
port, a new session uses a temporary port and keeps the original reservation.
See [Browser ports](https://github.com/lambdawalker/go.infra.composer/blob/3933abb034d0ecbfcaa6e3c467badd8292bb3d28/deploycli/README.md#browser-ports)
to choose, change or release a port.

1. Choose a deployment name. The wizard suggests the repository name followed
   by a random animal. Select a saved name to attach a new clone on this computer.
   A new vault takes its passphrase and confirmation in one dialog. Use
   **Generate passphrase** for a 25-word suggestion, **Show passphrases** to
   review it, and **Copy passphrase** to copy it to the clipboard.
2. After the vault dialog, choose **Cloudflare** or **AWS Route 53** and enter
   a base domain, such as `demo.test.example.com`, within an existing public
   DNS zone such as `example.com`. Cloudflare shows its API
   token field (Zone Read and DNS Edit access); Route 53 uses the AWS SSO profile
   selected for each stack. Leave the optional zone ID blank to find the closest matching public zone.
   A GitHub token can also be saved for the whole deployment.
3. The **Shared index** tab opens first. In its **Actions**, choose
   **Preview and deploy shared index**. Select an existing S3 state
   backend or enter `new` to create one. Review the saved Pulumi plan. **Apply
   saved plan** counts down from 15 seconds for ordinary changes. If the plan
   deletes or replaces resources, type the shared stack name to approve it.
   Its **Settings** show the bucket and state URL. **Topology** displays the
   index resources. Environment deployment
   becomes available after the index passes its readiness check.
4. Open **New Environment** from the main menu and create `dev`. Choose
   **Preview and deploy**. The saved discovery index receives the app URL.
5. To verify clone attachment, clone the repository into another directory on
   the same computer and launch the wizard. Choose the same deployment and open
   its saved `dev` environment. Use `--project <another-name>` to attach to a
   different deployment or start one.
6. Use **Remove this environment** for one app stack or **Tear Down All
   Environments and Index** for the named deployment. Review the targets and
   type the requested confirmation. These actions retain the state backend for
   redeployment.

**Global report** shows the selected deployment’s shared index and
environments. Its alerts, live checks and HTML download stay within that
deployment, even when other deployments also have a `dev` environment.

Deployment records, reports, and encrypted vault files are under
`~/.infra-composer/<deployment-name>/`. The checkout's ignored
`.deploy/deployment.json` holds its selection. The **Folders** tab
shows the saved local locations. An existing directory can be attached using
**Register existing shared index** in the index tab, with its backend and
Pulumi passphrase. Use **Check index status** after recovering an interrupted
index setup or an unavailable endpoint. The index tab also offers preview,
update, artifact reports, and removal after its environment stacks are empty.

After applying the index, verification retries transient DNS and API readiness
failures for up to two minutes. It retains the deployed outputs and distinguishes
DNS, TLS, timeout, HTTP status, and response-format failures. An HTTP 500 is
reported with its API Gateway request ID instead of an invalid-directory error.
Environment deployment remains blocked until a valid directory is returned.
Once a temporary outage resolves, **Check index status** restores readiness;
changes to the Lambda code or infrastructure must first be deployed.

Both stacks keep API Gateway access logs for seven days, including request IDs
and integration errors without request or response bodies. `apiLogGroup`
identifies the API logs. Index runtime logs are exported as `listLambdaLogGroup`,
`beginLambdaLogGroup`, `publishLambdaLogGroup` and `retireLambdaLogGroup`.
`lambdaLogGroup` remains an alias for the reader logs in the index stack.

## One operation per index Lambda

| Lambda | Route | Table access |
| --- | --- | --- |
| `listDeploymentEnvironments` | `GET /v1/environments` | `Scan` |
| `beginDeploymentEnvironmentChange` | `POST /v1/environments/{environment}/changes/begin` | `UpdateItem` |
| `publishDeploymentEnvironment` | `POST /v1/environments/{environment}/changes/publish` | `UpdateItem` |
| `retireDeploymentEnvironment` | `POST /v1/environments/{environment}/changes/retire` | `UpdateItem` |

Each operation has a separate executable, archive, IAM role and policy,
API integration, invocation permission and log group. The public reader cannot
write to DynamoDB. Each writer rejects other operation paths and bodies and
requires API Gateway's verified IAM identity. They share transport validation,
protocol types and the existing DynamoDB store. The app executable handles only
the greeting app and its health endpoint; it no longer switches to index mode.

Composer supplies four independent index archives by default. The wizard
builds and locks them through preview and apply, passing their paths as
`listArchive`, `beginArchive`, `publishArchive` and `retireArchive`. Environment
deployment builds the separate test-app archive.

The directory retains `schemaVersion: 1` and adds
`"changeProtocol": "operation-paths-v1"`. The updated wizard reads that capability
before a write. Indexes without the field continue using the legacy `/changes`
endpoint. Unknown protocols stop the operation; failed writes are never retried
through another endpoint. Bodies retain `operation`, `revision` and
`configuration` as appropriate. `begin` reserves a revision while preserving
the previous published entry. `publish` and `retire` reject stale revisions.
Retirement retains the revision counter to prevent stale writers from restoring
a removed entry.

The pinned Infra Composer module owns the four Lambda executables and shared index Pulumi program. This repository owns the greeting environment. Its `StandardIndex` settings retain the `greeting-discovery` project and `shared` stack prefix used by existing deployments.

### Moving an existing four-Lambda index to Composer

Pull the updated feature, restart the wizard, and run **Shared index → Preview index changes** against the existing deployment. The Lambda binaries may update when built from their new module path. Check that the preview keeps the directory table, API, hostname and existing resource identities before applying the saved plan.

### Upgrading an older single-Lambda index

Pull this version, restart its pinned wizard and deploy the shared index before
deploying environments. Pulumi aliases adopt `handler`, `role`, `policy`, `logs`
and `integration` as the read-only operation. Three writers are added and the
combined `changeRoute` and `changePermission` are removed. The directory table,
its protection, API, public URL and domain resources keep their identities.
Review this migration in the saved preview. Older wizard versions cannot write
to the new index because the combined `/changes` endpoint is removed.

Custom publisher IAM policies must allow `execute-api:Invoke` on the three
operation paths for their environment. For example,
`<execution-arn>/$default/POST/v1/environments/dev/changes/begin`, with equivalent
statements for `publish` and `retire`. Permission for the exact old `.../changes`
path does not authorize these new paths.

The Composer standard index catalog covers every index operation resource and
its purpose, callers, permissions and diagnostics. AWS metadata matches the
report catalog. Cloudflare DNS comments use concise summaries of at most 100
characters to support Free zones; the detailed descriptions remain in the
wizard and reports. The wizard also describes its S3 state bucket.
Reopen the wizard for updated saved topology descriptions, generate a report for
new exports, and deploy the index to update cloud metadata. Tests verify all
three DNS configurations, resource coverage, migration aliases, isolated
archives and roles, handler authorization and revision fencing.

To rebuild an older or incomplete topology, open **Shared index → Actions →
Generate index artifact report**. The wizard reads the registered Pulumi stack
and resolves relationships from resource IDs, logging destinations and Pulumi
dependencies. **Preview index changes** supplies the planned relationships for
resources that have yet to be created. Both actions can run before deployment.
The manifest explicitly groups only dedicated execution roles and DNS records.

In artifact details, hover or keyboard-focus the **Depends on**, **Used by**, or
**Subartifacts** heading to highlight all its listed items in amber in both the
topology and artifact tree. Each row highlights just that item. The selected
artifact retains its blue outline. Collapsed or filtered targets appear only
for the preview, and clicking the item selects it. These outlines follow the
artifact models; platform borders keep their normal appearance. Pull the updated
wizard pin and restart the wizard to use this interaction; no cloud deployment
is needed.

## Domain settings and upgrades

The shared index and every environment show the same **Domain** panel, alongside
separate **AWS SSO**, **Pulumi**, and **Credentials and vault** panels. Cloudflare
and GitHub tokens are shared by the named deployment; Pulumi passphrases remain
scoped to each stack. Green **Saved in vault** ribbons identify saved values.
Blank credential fields retain the saved tokens.

The local vault password and the Pulumi stack passphrase are separate. If the
wizard cannot unlock saved credentials during configuration, it identifies the
file and asks for the original local vault password again. It preserves the
encrypted file and clears the rejected password from the session. Vault files
are bound to their saved paths; moving a checkout is supported because the named
deployment stays under `~/.infra-composer/`, but copying a vault to another path
does not migrate its encryption. Restore its original location or a backup
rather than deleting it. Once deployment-wide credentials exist, retained
per-stack credential vaults no longer block configuration or teardown.

Open **Settings → Domain → Edit domain settings** on the index or an
environment to revise the shared domain. The wizard uses these project policies
from [deploy.json](deploy.json):

| Policy | Effective value | Where to see it |
| --- | --- | --- |
| `DeploymentDomain` | Required for the DNS and TLS test | **Enable custom domain** is checked and read-only. The provider, base domain, and zone remain editable. |
| `EnvironmentHostnames` | Off by default | **Stack hostname** shows the deployment-specific name in **Domain**. Composer's short-hostname and primary-environment controls depend on this flag. |
| `AllowProduction` | Off by default | **New Environment** accepts nonproduction names. The wizard reports the restriction if you submit `prod` or `production`. |
| `GitHub.Prompt` | Off by default | Use **Actions → Configure GitHub deployment** once the index is ready. |

Some project policies still need an effective-value indicator in the browser.
[Composer visibility audit](https://github.com/lambdawalker/go.infra.composer/blob/a7d7c3184b0795422798044f835c5393f58bcec2/deploycli/docs/wizard-option-visibility-audit.md)

Nonsecret domain settings live in `domain.json` and shared tokens are
encrypted in `credentials.bin` under `~/.infra-composer/<deployment-name>/`.
Changes apply on the next deployment of each stack. Reopen from a new clone to
reuse these settings without entering the domain or tokens again.

Infra Composer supplies distinct names beneath the chosen base domain:
`index-<deployment-slug>.<domain>` and
`env-<environment>-<deployment-slug>.<domain>`. The slug includes a stable hash,
so multiple deployments of this repository use separate DNS records. Both
Pulumi programs create an ACM certificate, its DNS validation record, an API
Gateway custom domain and mapping, and a DNS-only CNAME at the selected provider.
The zone must be accessible to each stack's credentials. A base domain need not
be a separately hosted zone: `demo.test.example.com` can use the `example.com`
zone while keeping every stack hostname beneath `demo.test.example.com`.
Automatic lookup selects the closest matching public zone; an explicit zone ID
selects that zone directly and verifies that it contains the base domain.
Ambiguous matches, unrelated zones, private Route 53 zones, and provider errors
stop the preview with an actionable error. The existing public
zone and domain registration are not created or owned by these stacks.

The Pulumi programs now use Go to select the appropriate DNS provider. Existing
resource names, project names, and directory deletion protection are preserved.
Legacy stacks with no domain configuration continue to use their AWS endpoints
until updated through the wizard. Review the saved preview before applying;
no cloud changes happen merely by configuring the domain. Teardown removes the
stack's certificates, mappings, and DNS records along with its other resources.

## Local checks

```sh
go test ./...
go vet ./...
(cd infrastructure && go test -race ./... && go vet ./...)
```
