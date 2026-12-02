# AWS test feature

This repository exercises Infra Composer's named-deployment registry. It
contains a small Go greeting feature, an API Gateway test app, and a separate
shared environment directory. The app serves `GET /greeting?name=lion` and
`GET /health`. The directory lists deployed app URLs at `GET /v1/environments`
and authenticates publication and retirement through AWS IAM.

## Run the wizard

Install Go 1.27.3+, AWS CLI v2, and Pulumi CLI v3. Use an AWS SSO profile with
permission to manage the resources in the Pulumi projects. On macOS or Linux,
run `./deploy.sh --server`. On Windows, run `.\deploy.bat --server`.

1. Choose a deployment name. The wizard suggests the repository name followed
   by a random animal. Select a saved name to attach a new clone on this computer.
   A new vault takes its passphrase and confirmation in one dialog. Use
   **Generate passphrase** for a 25-word suggestion, **Show passphrases** to
   review it, and **Copy passphrase** to copy it to the clipboard.
2. The **Shared index** tab opens first. In its **Actions**, choose
   **Preview and deploy shared index**. Select an existing S3 state
   backend or enter `new` to create one. Review the Pulumi preview and type the
   shared stack name to apply it. Its **Settings** show the bucket and state URL,
   and its **Topology** displays the index resources. Environment deployment
   becomes available after the index passes its readiness check.
3. Open **New Environment** from the main menu and create `dev`. Choose
   **Preview and deploy**. The saved discovery index receives the app URL.
4. To verify clone attachment, clone the repository into another directory on
   the same computer and launch the wizard. Choose the same deployment and open
   its saved `dev` environment. Use `--project <another-name>` to attach to a
   different deployment or start one.
5. Use **Remove this environment** for one app stack or **Remove All
   Environments and Index** for the named deployment. Review the targets and
   type the requested confirmation. These actions retain the state backend for
   redeployment.

Deployment records, reports, and encrypted vault files are under
`~/.infra-composer/<deployment-name>/`. The checkout's ignored
`.deploy/deployment.json` holds its selection. **Settings → Deployment folders**
shows the saved local locations. An existing directory can be attached using
**Register existing shared index** in the index tab, with its backend and
Pulumi passphrase. Use **Check index status** after recovering an interrupted
index setup or an unavailable endpoint. The index tab also offers preview,
update, artifact reports, and removal after its environment stacks are empty.

## Local checks

```sh
go test ./...
go vet ./...
```
