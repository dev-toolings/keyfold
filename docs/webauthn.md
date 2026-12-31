# Keyfold web unlock and security keys

## Sign in with a security key

Use the web vault at an explicitly allowed HTTPS host on port 443. Preserve
the host at the reverse proxy. The browser must support WebAuthn and the
public key credential JSON conversion methods. Older clients can still use
the authenticator app. Separate origins require separate registrations.

Enable two-step login. In Settings, name a passkey or FIDO2 security key,
enter a fresh authenticator code and complete the browser prompt. The
authenticator must support user verification, such as a device unlock or
a FIDO2 PIN. A touch-only key is insufficient. Register at most 20 keys.
Changing or removing a key requires an active session and fresh verification.
Remove the old registration and enroll another to replace it.

At online sign-in, provide the owner email if requested, then select the
security key option. Keyfold verifies the assertion once, within 60 seconds,
and releases only the encrypted identity. The master password still opens
it locally. The standard vault challenge must succeed to start a session.
Canceling the prompt leaves the code option available. Removing the last
key keeps TOTP active. Disabling TOTP removes the registered keys and
recovery codes. A lost device also needs session revocation.

## Local unlock

On a synchronized device, Settings offers local unlock when the browser
reports a user-verifying platform authenticator and the WebAuthn PRF
extension. Confirm your master password and follow the platform prompts.
The device may offer its own PIN or biometrics. Keyfold receives no biometric
sample. A separate optional 6 to 12 digit PIN changes the PRF input. This
PIN always requires platform verification too. Five failed local decryptions
remove the local enrollment. The attempt counter belongs to the browser
profile and cannot protect against storage rollback. A canceled verification
does not spend an attempt.

The local encrypted identity is bound to the current password wrapper.
Changing it, removing the offline copy, or receiving a rejected session
invalidates local enrollment. A disconnected device learns about revocation
only on reconnection. Locking retains encrypted records and queued work.
As with other browser data, clearing the profile removes local access.
Revoking local enrollment does not delete credentials in the OS provider.

The web vault locks after 15 minutes by default. Change the interval in
Settings. Interaction in any unlocked tab extends it. Background refresh
does not. A protected item requests the master password once per dialog and
revision. This is a web display safeguard. It adds no independent encryption,
and does not change CLI or agent grants.

Clipboard cleanup defaults to 30 seconds. When the page has focus and
permission to read the clipboard, Keyfold checks the current text before
clearing it. Browsers cannot guarantee an atomic compare and clear. Clear
the clipboard manually when switching applications or denying access.

## Checks

Run `go test ./internal/api -run TestWebAuthn` for the synthetic registration,
login, verification and revocation path. Run
`bun test apps/web/src/lib/device-unlock.test.ts` for local envelope checks.
These tests do not establish device support. On a disposable vault, verify
hardware registration, user cancellation, airplane mode after a cold start,
device restart, and fallback to the master password before relying on it.

## Emergency access within an enabled family

The owner chooses a verified member and a delay of 1 to 30 days. Compare
the recipient identifier independently before inviting them. The contact has
24 hours to accept. The owner then has 24 hours to select one unprotected
login and confirm using the master password and a fresh authenticator code.
Only the name and password are included in a static snapshot encrypted for
the contact. No account recovery authority, TOTP seed or vault key is shared.

The grant expires 90 days after confirmation. The contact must request
access and wait through the chosen delay. The owner sees a notice in the
unlocked online web vault at startup, on focus and every five minutes.
There is no email or push notification. The contact can cancel a pending
request. The owner can deny a request or revoke the grant. After the delay
the contact may release and read the snapshot for up to 24 hours within
the grant lifetime. Revocation cannot recall copies already obtained.
The server enforces the delay and must be trusted to withhold ciphertext.
Membership removal discards outstanding grants.
