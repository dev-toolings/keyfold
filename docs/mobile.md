# Native vault bridge

`packages/mobile` reuses the Go vault and OTP packages. Its public surface
uses strings, byte slices, integers, booleans and errors for native bindings.
It has no access to the CLI agent, database or filesystem. Running the Go
package tests or cross-compiling the library does not produce a signed app.

## Host contract

1. Use a distinct `NewVault` per HTTPS origin and account. Redirects are
   refused. Call network and password operations off the UI thread.
2. On enrollment, call `SignIn(password, code)` then `Sync()`. The code is
   the current second factor when required. Only the wrapped identity,
   ciphertext, revision metadata, origin and sync time enter the authenticated
   snapshot. A session token never enters it.
3. Persist the returned bytes atomically under platform data protection.
   Keep the previous file on failure. Mark the device ready only after that
   commit. Treat `Unreadable()` above zero as partial coverage. `LastSync()`
   returns Unix seconds from the successful fetch, independent of persistence.
4. On launch call `Unlock(snapshot, password)` locally before any network
   request. There is no mandatory expiry. `Search(query)` returns JSON
   summaries. `Read(id, password)` returns full native item JSON. `Code(id,
   unixSeconds, password)` returns a TOTP. Pass an empty password for
   ordinary records. Protected records require the master password.
   File references are available, file contents are not cached.
5. Call `SignIn` to reconnect. `UpdateValue(id, value, password)` supports
   online login, token and note edits with history and revision checks.
   Refresh after writes, conflicts or an uncertain network result. There
   is no queued offline mutation.
6. Call `Lock()` on inactivity and remove rendered data and clipboard
   contents owned by the app. It drops the local session immediately and
   attempts remote logout. On sign-out also delete persisted bytes and any
   local unlock material. If `Rejected()` is true, discard local data before
   restarting. A transport outage alone permits continued local reads.

The host must implement Keychain or Keystore protection, optional biometric
enrollment and invalidation, clipboard lifetime, idle timers, shared-container
access, app-switcher redaction, exclusion from backups and OS search, and
signed application packaging. These platform integrations are not provided
by the Go library. Do not retain, log or index responses or passwords.

For biometric opt-in, generate 32 random bytes on the device, encode them
as Base64, and store the resulting secret under device-only protection with
biometric enrollment invalidation. Pass that secret to `DeviceCopy` after
sync, then use `Unlock` with that copy and the released secret. Never store
the master password. Refresh or discard this additional copy after sync.
Protected item prompts still require the original master password.

## Credential pickers

The [iOS extension](../apps/ios/Provider/KFCredentialProvider.m) opens an
interactive credential list using the app group's encrypted snapshot.
It does not populate the system identity index. On iOS 18 or later it also
implements [one-time code selection](https://developer.apple.com/documentation/authenticationservices/providing-one-time-passcodes-to-autofill).
On earlier systems, open the account in Keyfold to copy the code.

The [Android service](../apps/android/src/main/java/app/keyfold/AutofillService.java)
uses [authenticated Autofill](https://developer.android.com/identity/autofill/autofill-services).
A password or OTP hint triggers the locked picker. Unlock with the master
password and select one account. For native apps, add a login URL in the
form `androidapp://<lowercase SHA-256 certificate hex>@<package>`.
Verify the certificate against the publisher first. Only the installed
app's current single signing certificate qualifies. An HTTPS domain
reported by a view is accepted only with Android's verified domain state
for that application on API 31 or later. This deliberately excludes generic
browser fields without a verified relationship, untrusted web views,
ambiguous fields and multi-window forms.

Both hosts request only exact HTTPS origins or pinned applications.
An exact URL rule requires the full URL. Unsupported matching rules, archived
records and records requiring a separate password prompt are omitted.
The bridge checks the service a second time at selection and returns only
the requested password or current verification code. Reopen the picker if
the local copy changes.

## Save requests and platform limits

The iOS extension requires an SDK with [ASSavePasswordRequest](https://developer.apple.com/documentation/authenticationservices/assavepasswordrequest)
(iOS 26.2). It declines unattended saving and requests an interactive screen.
Android asks through SaveInfo when both username and password have explicit
hints. Accepted requests open a separate confirmation activity. No password
goes into an Intent or a persistent queue. Both paths require online login
and a fresh inventory. The owner sees the service, username and vault and
confirms creation or the single matching account. Ambiguous accounts and
partial inventories are refused. Updates use the previous ETag and keep
password history. Creation requires an unused vault-specific item ID.
After an iOS extension save, sync the containing app to refresh its offline
copy. Android refreshes the local copy after the server accepts the write.
On unsupported forms or OS versions use Add or update login in the online
app. On a network error, sync before retrying.

No native passkey capability is advertised. Imported ES256 data alone does
not supply a platform authenticator. The iOS app still requires a verified
relying-party registration and assertion implementation, the matching
AuthenticationServices entitlement and device tests. Android still requires
a Credential Manager provider, trusted calling-app validation and verified
association with each relying party. Both require user-verification tests
and durable credential registration before responding to an OS request.

Verify on physical hardware with two accounts, a mismatching service,
cancellation, midnight or TOTP rollover, device lock, sign-out, no network,
and a changed or removed account. Native extension memory limits and provider
entitlements require device validation before distribution.
