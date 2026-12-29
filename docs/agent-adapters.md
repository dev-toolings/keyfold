# Owner-side agent adapters

Each JSON object below is one profile rule. Replace the illustrative paths,
hosts, IDs and vault references on the owner side. Keep the profile, programs,
dependencies, configuration files and credentials outside the agent's writable
and readable mounts. Use a separate OS identity for the agent. A program with
the owner's privileges can read, log or forward credentials.

## Fixed commands

Every command requires approval. The agent selects the operation by name.
Only the owner supplies the absolute executable and argument vector. There is
no shell expansion or stdin. The working directory is `/`. The child receives
`PATH=/usr/bin:/bin` and optionally one variable named by `env` with the value
resolved from `ref`. Omit both fields when no injection is needed. Never put
credentials in arguments. Use a dedicated account where other processes cannot
read the child's environment.

A zero exit returns `{"status":"ok"}`. Output and diagnostics are discarded.
Launch failure, nonzero exit and timeout return an error. The earlier of the
caller deadline and 30 seconds limits the direct child. Descendants and remote
work may continue. Avoid background jobs and enforce remote timeouts. Review
the destination and any side effects before approval.

### Shuttle status

```json
{
  "name": "shuttle-status", "service": "shuttle", "kind": "command",
  "approval": true,
  "command": ["/usr/local/bin/shuttle", "status", "--config", "/etc/shuttle/config.json", "--env", "staging"]
}
```

This checks whether Shuttle could retrieve status. An unhealthy stack can
still produce a successful report. Configure the staging overlay and
noninteractive transport on the owner host. If Shuttle requires a home
directory, project directory or additional tools, use a trusted owner-only
wrapper that sets fixed paths and runs this exact command. No SSH agent socket
is inherited. Deployment would require a separate approved rule.

### SSH service check

```json
{
  "name": "ssh-health", "service": "ssh", "kind": "command",
  "approval": true,
  "command": ["/usr/bin/ssh", "-F", "/dev/null", "-T", "-o", "BatchMode=yes",
    "-o", "IdentitiesOnly=yes", "-o", "StrictHostKeyChecking=yes",
    "-o", "UserKnownHostsFile=/etc/keyfold/known_hosts",
    "-i", "/etc/keyfold/probe_key", "probe@host.example.org", "/usr/local/bin/check-service"]
}
```

Provision the host key independently and restrict the dedicated SSH key on
the remote host to the fixed check with forwarding disabled. The remote host,
its shell and the check are trusted. Use an exit code that reflects health.

### PostgreSQL connectivity

```json
{
  "name": "db-health", "service": "postgres", "kind": "command",
  "approval": true, "ref": "kf://db-probe/password", "env": "PGPASSWORD",
  "command": ["/usr/bin/psql", "-X", "-w", "-v", "ON_ERROR_STOP=1",
    "-d", "host=db.example.org dbname=app user=probe sslmode=verify-full sslrootcert=/etc/keyfold/db-ca.pem connect_timeout=5",
    "-c", "SELECT 1"]
}
```

Trust only the configured database and CA. Grant the probe role minimal
read-only access. This checks connectivity and execution of one literal query.
No SQL, host, command flags or query results cross the session socket.

## GitHub App pull request status

```json
{
  "name": "pr-state", "service": "github", "kind": "api",
  "method": "GET", "origin": "https://api.github.com",
  "path": "/repos/example/project/pulls/42", "fields": ["state", "merged"],
  "ref": "kf://github-app/value",
  "github": {"appId": 123, "installationId": 456, "repository": "example/project"}
}
```

Store the RSA private key as unencrypted PEM in the vault. Choose the
installation for the named owner and restrict it to the intended repository.
The broker signs a short-lived App JWT and requests an
[installation token](https://docs.github.com/en/rest/apps/apps#create-an-installation-access-token-for-an-app)
for the repository name within that installation with `pull_requests: read`.
Only fixed GET requests under the configured repository are accepted. Omit
`header` and `prefix`. Expired tokens, redirects and failed exchanges stop the
operation. The broker does not cache tokens. Ending the session cannot revoke
a token already issued by GitHub.
