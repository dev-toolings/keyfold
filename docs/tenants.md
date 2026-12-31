# Separate private vaults on one installation

This optional mode serves a primary vault and additional independently enrolled
vaults. Each owner controls a distinct encryption identity, master password,
second factor, session database, attachments and recovery process. The host
administrator is trusted to manage paths, routing, binaries and TLS. This is
not isolation from a compromised host or a shared database with organization
roles. There is no shared key, account discovery or public
registration.

## Enrollment and access

1. Keep the existing primary data directory and allowed hosts. Give each
   additional account a new HTTPS DNS name and a dedicated private directory
   outside every other vault. Never reuse a former owner's origin. Do not mount
   another vault's files, use hard links or expose private data as web assets.
2. Invite the owner privately and enroll their independent vault through the
   normal single-owner setup on an isolated instance. Have them enable TOTP.
   Stop that instance before attaching its existing directory. The primary
   setup email, mailer and install token do not apply to secondary accounts.
   There is no automated invitation flow in this mode.
3. Add a separate flag such as
   `-tenant second.example.test=/srv/keyfold/second` per additional account.
   Configure the TLS proxy to preserve Host and reject unknown or mismatched
   hosts. Only expose the proxy. The underlying listener is private. Never
   route accounts by a URL prefix, client-provided header or query field.
4. Sign in at each distinct origin. The PWA assets are shared but browser
   storage, service workers and host-only session cookies belong to separate
   origins. A different port alone is insufficient. CLI users must keep
   separate OS profiles or separate runtime and configuration directories.
   Keep every export and recovery archive in the intended owner's private
   location. Administrative tools still act on exactly one explicit data path.

## Recovery, removal and migration

No primary migration is needed. Omitting all tenant flags preserves the normal
single-owner handler. Existing accounts keep their data and session policy.
Restore an existing archive using the normal [restore procedure](backup.md)
in an empty directory belonging to that account alone. Check identity and
factor enrollment before adding the route. An archive can restore old sessions
and factor state. Revoke other sessions and rotate factors before restoring
network access. Never serve a clone under another hostname.

To recover a lost second factor, remove that account's route, restart, and
use single-owner recovery locally with that account's data directory. Re-enable
TOTP before reattaching it. The administrator cannot recover a lost master
password. To offboard, remove the route and proxy entry, restart, and retain
or destroy files separately under the owner's retention policy. Detaching a
route does not invalidate stored credentials or erase disconnected copies.
Revoke sessions before reattachment. Do not reassign the origin or directory
to another person.

## Optional family membership

Start with at least two enrolled accounts and add `-family` explicitly. One
household belongs to the primary store. Without this flag the family endpoints
are absent. The first owner is the primary vault. The account ID is a SHA-256
fingerprint of a public recipient. Verify IDs privately before inviting people.
Invitations appear only in the application, expire after 24 hours, and require
the invited account to accept. Revoking a pending invitation prevents joining.
A transfer requires an offer by the owner and acceptance by the new owner.
The sole owner cannot leave. Transfer before removing or rekeying an owner.

| Permission | Owner | Administrator | Member |
| --- | --- | --- | --- |
| Invite or revoke invitations | Yes | Yes | No |
| Remove a member | Yes | Ordinary members only | No |
| Change roles, groups or grants | Yes | No | No |
| Create a collection | Yes | Yes | No |
| Read or write a collection | Always | By grant | By grant |
| Leave the family | After transfer | Yes | Yes |

Group access combines view and edit, with edit taking precedence. A direct or
group denial overrides either permission for non-owners. Administrators do not
automatically gain access to data. Only the owner can change a grant. The
last 200 policy actions contain timestamps and identifiers, never record
contents. Each write requires the current revision. On a conflict, refresh
and review the proposed change again. The family row is limited to 16 MiB.

A shared item is a separate copy. A client creates one age envelope for each
authorized account. Only the caller's envelope is returned. New readers need
an existing editor to republish earlier records. Removing access drops affected
envelopes immediately. A change that would orphan an item fails. Previously
downloaded copies cannot be recalled. Rotate exposed secrets after removal.
Private folders, attachment files, trash and personal exports do not include
the collection. Shared deletions are permanent. Clients must exclude attachments
and passkeys because the server cannot inspect encrypted item payloads.

Restore the primary store and the original recipients together. Do not expose
an older policy until memberships and grants have been reconciled. Disable
family mode only after transferring ownership and removing affected members.
Rekey changes the account ID and needs a new invitation. Losing every owner
identity is not recoverable through the administrator.

## Optional directory integration

Directory management requires family mode. These controls are limited to
organization access. They do not grant an administrator the owner's decryption
key or permit a directory to open personal items. Deactivation withdraws
organization membership and grants and invalidates current server sessions.
The former member retains their private vault and can log back into it.
Already downloaded data cannot be remotely removed. A new join requires
acceptance. The sole owner must transfer ownership before deactivation.
Only configure trusted operators and services for directory writes.

### Federated authorization

For externally authenticated organization clients, configure
`KEYFOLD_ORG_ISSUER`, `KEYFOLD_ORG_AUDIENCE` and
`KEYFOLD_ORG_PUBLIC_KEY_FILE`. The latter points to the issuer's pinned RSA
public key in PEM format. Reload after provider key rotation. Supplying any
one of the settings enables the gate. A missing or unreadable key denies
non-owner organization requests. The family owner retains local access.
Keep that account separately protected for recovery.

Provision the exact provider subject as the SCIM external ID or LDAP entry
UUID. Verify the binding to the owner's public recipient fingerprint out of
band. Never derive it from a display name or email. Validation requires RS256,
the configured issuer, one matching audience, the exact active subject and
an unexpired token. A valid Keyfold session is always required. The provider
cannot release a vault key.

For interactive OpenID Connect, register a public client using authorization
code flow, PKCE S256, the `openid` scope and a query-mode callback. Register
each exact HTTPS callback at `https://<vault-host>/api/v1/oidc/callback` on
the standard HTTPS port. Set the audience to that client ID and configure
`KEYFOLD_ORG_AUTH_URL` and `KEYFOLD_ORG_TOKEN_URL` to the provider's absolute
HTTPS endpoints without query parameters. Neither endpoint redirects nor
client secrets are supported. Configure the proxy to omit query strings
from access logs. The authorization code and state pass through the callback.
Access and identity tokens stay on the backend.

Open Settings after unlocking and select Organization sign-in. A separate
five-minute HttpOnly cookie binds the return trip to this browser while the
Keyfold session cookie stays Strict. The server verifies one-use state,
PKCE, nonce, issuer, subject, audience and the original session. Success
authorizes that session in memory for up to 15 minutes or token expiry,
whichever comes first. Membership and session validity are checked on each
request. Restarting clears approvals. An outage prevents new approvals.
Repeat sign-in from Settings after expiry.

For an integration that already obtains its own ID tokens, omit both endpoint
settings and supply the signed identity token in `X-Keyfold-ID-Token` with
each non-owner family request. Interactive mode disables this header path.
The CLI does not implement the interactive browser redirect.

### SCIM subset

Use the primary host only. Set `KEYFOLD_SCIM_OWNER` to the primary account ID
and `KEYFOLD_SCIM_TOKEN_SHA256` to the lowercase SHA-256 digest of a dedicated
high-entropy provisioning bearer token. Store that token outside the vault.
Use a different token per deployment. Rotate it by replacing the configured
digest and restarting. Provisioning requests use HTTPS and a bearer header,
not an owner session. An incorrect organization binding is refused.

The supported SCIM 2.0 subset lives under `/api/scim/v2/Users` and
`/api/scim/v2/Groups`. Use GET for lists and individual resources, POST for
creation, PUT with the complete resource for replacement, and DELETE for
deactivation or group removal. Lists use one-based `startIndex` and `count`
with at most 100 records returned. Filtering, PATCH and bulk are unsupported.
Errors use SCIM status and detail fields. A stale policy write returns 409.

Map the stable subject to `externalId`, provide `userName` and `active`, and
include the verified Keyfold account ID in `keyfoldAccount` on create. Users
must already have an attached private vault. Repeating the same creation
returns the existing account. DELETE retains a disabled record to preserve
the identity binding. A group requires `externalId`, `displayName` and
`members`, an array of objects with the active member's account ID as
`value`. Group membership requires prior acceptance of the invitation.
Collection policy remains an owner decision.

### LDAP preview

Configure the operator-only regular file at `KEYFOLD_LDAP_FILE` with mode
0600 or stricter outside the data and web roots. Use a read-only directory
account, a trusted TLS certificate and JSON fields `url` (an LDAPS origin),
`base` (search DN), `filter` (explicit subtree filter), `bindDN`, `password`
and `groups` (a mapping of exact memberOf DNs to dedicated 32-digit lowercase
hexadecimal group IDs). Never map groups managed by another source.
The directory must expose entryUUID, uid, keyfoldAccount and accountStatus
(active or disabled) for every row, and memberOf for managed group members.
Scope the search to existing enrolled vaults. The connector does not follow
referrals. Missing identity attributes, ambiguous accounts, referral results,
search errors and results reaching 1000 entries abort the operation.
Only use a directory account with full visibility of the configured scope.
An LDAP server that silently hides rows can make them appear removed.

POST an empty JSON object to `/api/v1/family/ldap` as the current family owner.
The preview shows additions, updates, removals and changed groups. Review the
entire result before applying. POST the returned `preview` value and the
exact number of removals as `confirmRemovals`. The server reads the directory
again and rejects changed results or a stale family revision. A second
identical reconciliation writes nothing. Group membership for a newly
invited user is applied on the next sync after they accept.
