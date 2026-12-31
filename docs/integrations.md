# Scoped integrations v1

## Standing grants

On Linux, use `kf agent grants -status` with the owner vault unlocked. Each row has an item name, grant date and state. A fresh complete inventory is required. A locked client, unreachable service, incomplete inventory or unreadable local grant produces `unknown`. `deleted` means the name is absent, including after a rename. `changed` compares the originally populated fields. Changes to other metadata do not rotate a grant.

Use `kf agent renew ITEM` at an owner terminal to replace only the approved fields, or `kf agent ungrant ITEM` to remove local access. Both require fresh authentication and confirmation. A new field needs a new grant. Standing access survives a lock, network outage and reboot. A stale copy still works until replaced or removed. These commands do not change provider keys, rewrite files or invalidate credentials outside Keyfold.

## Restricted SDK

The source distribution contains Go `keyfold/packages/sdk/v1` and Bun TypeScript `packages/sdk/v1/client.ts`. Import directly in this checkout. No package is published. Both clients require the absolute path of a mounted restricted socket. The owner defines the profile, exact allowed operations, lifetime, approvals and budget. Never supply the owner socket. Avoid logging operation responses, paths, credentials and private profiles.

```go
c, err := sdk.New("/run/keyfold/demo.sock")
if err != nil { return err }
s, err := c.Session(ctx)
if err != nil || s.Profile != "demo" { return sdk.ErrDenied }
reply, err := c.Invoke(ctx, "demo.plan")
```

```ts
import { Client } from "./packages/sdk/v1/client"
const client = new Client("/run/keyfold/demo.sock")
const signal = AbortSignal.timeout(5000)
const session = await client.session(signal)
if (session.profile !== "demo") throw Error("denied")
const reply = await client.invoke("demo.plan", signal)
```

The stable v1 errors are `invalid`, `unavailable`, `unsupported` and `denied`. Cancellation uses the Go context error or TypeScript `cancelled`. A missing legacy session shape is unsupported. An operation may reply with `pending`. Ask the owner to approve, then repeat. Never infer success or retry automatically after an uncertain result.

## Machine gate

The experimental routes require an embedding application to enable `api.Options.EnableMachines`. They are disabled on the shipped server. No existing session or deposit key becomes a machine. Each grant binds one opaque project ID, one environment and one operation for at most 30 days.

An authenticated owner posts `{action,machine}` to `/api/v1/machines/challenge`. For enrollment the machine contains fresh random 32-character lowercase hexadecimal `id`, opaque `project` of the same format, `environment` (local, preprod, prod), `operation` and an RFC3339 `expires`. Decrypt the returned challenge with the unlocked owner key. POST the same request plus `challenge` (returned ID) and `answer` (base64) to `/api/v1/machines/change`. Proof is bound to the session and entire change. Actions are `enroll`, `rotate`, `disable` and `revoke`. Only enrollment and rotation return a one-time credential. Deliver through a private channel to an existing owner-only token file, never via logs or command arguments. Rotation re-enables a disabled machine without changing scope or expiry. Revocation is final. GET `/api/v1/machines` shows lifecycle state, last use, authorized check count and expiry. A check records admission only, not a completed task.

## Trusted supervisor

Build with `go build -o bin/kf-supervisor ./integrations/v1`. Run with one absolute private JSON file path. Example for an isolated test host:

```json
{
  "server": "https://vault.example.test",
  "id": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  "project": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
  "environment": "local",
  "operation": "terraform.plan",
  "socket": "/run/keyfold/demo.sock",
  "tokenFile": "/run/keyfold/demo.machine"
}
```

The owner creates a separate private, single-command profile. Its name must be `machine.<id>.<project>`, its service the environment and its fixed command operation the name below. Bind the exact item and field in that profile. Both files require private permissions. Start that profile in an authorized environment using the existing broker workflow. The trusted supervisor must exclusively control the socket and configuration. Giving either to the workload would let it bypass the preflight or redirect the credential. The gate checks the central HTTPS service on every invocation, including after approval. Refusals, network loss and malformed responses block execution. Revocation cannot stop a command already in flight or erase delivered data.

Example for an owner-reviewed Terraform workspace:

```json
{
  "name":"machine.aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
  "ttlSeconds":300,
  "maxCalls":2,
  "rules":[{
    "name":"terraform.plan","service":"local","kind":"command","approval":true,
    "ref":"kf://demo-registry/value","env":"TF_TOKEN_registry_example_test",
    "command":["/usr/bin/terraform","-chdir=/srv/demo/terraform","plan","-input=false","-no-color"]
  }]
}
```

Only approve a reviewed, fixed executable and working directory. Commands receive a minimal environment and no captured diagnostic streams. Never bind a shell, untrusted plugin or editable workspace.

* **Terraform**. Use `terraform.plan` only with provider or registry authentication via the CLI environment. The example in `integrations/v1/terraform` declares only non-sensitive scope metadata. Never put secrets in variables, plans, resources, state or outputs. No arbitrary Terraform configuration can be guaranteed safe by this adapter. Refuse unreviewed workflows.
* **Ansible**. Set `operation` to `ansible.lookup` in the enrollment, supervisor and profile. Bind `KEYFOLD_APPROVED_VALUE` to the single chosen reference and use the absolute path to `ansible-playbook` with `-i localhost,` and the absolute `integrations/v1/ansible/example.yml` path. The local lookup accepts only `approved.value`. Keep `no_log: true`, avoid debugging and fact caching, skip consuming tasks in check mode. The value exists in the process environment and memory.
* **Kubernetes**. Set `operation` to `kubernetes.sync`, add `namespace` to the supervisor mapping and name the approved command `kubernetes.sync.<namespace>`. Build `go build -o bin/kf-sync ./integrations/v1/kubernetes`. Bind `KEYFOLD_APPROVED_VALUE` and fix the arguments to namespace, Secret name, existing data key and machine ID. Run the broker inside that namespace. Allow only get and patch of the named Secret via resourceNames. Precreate it with the matching `keyfold.io/machine` annotation. The adapter checks the mounted namespace, TLS CA, ownership, UID and resource version. Each run reconciles once. An unchanged value skips the patch. The Secret contains reversible base64, visible to authorized readers and consuming pods. Restrict RBAC and enable encryption at rest. Revocation prevents further runs. The resource owner removes the field or Secret after retiring the workload. No automatic deletion or continuous controller is installed.

Run `go test ./packages/sdk/v1 ./integrations/v1/...`, `bun test packages/sdk/v1` and the synthetic provider examples locally. Live machine enrollment and cluster lifecycle remain unverified.
