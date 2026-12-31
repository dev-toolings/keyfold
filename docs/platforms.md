# Native vault hosts

Both apps consume the Go bridge described in [mobile.md](mobile.md).
Sign in with the HTTPS origin, master password and verification code if
required. Sign-in explicitly synchronizes a local copy. Unlock offline
always reads that copy first and never attempts a write or network request.
To reconnect from an offline session, lock and choose Sign in and sync.
To use another server, sign out and remove the current copy first.

When a system prompt is unavailable, choose Add or update login in the
unlocked online app. Enter the HTTPS service and username and review the
destination account before entering the new password. Confirm Create login
or Update matching login. Cancel to leave the existing value unchanged.
After a conflict, sync first and check the matching account again. The local
offline view never queues password changes.

A foreground session locks after five minutes without interaction or on
backgrounding. Clipboard clearing applies only to the clip written by the app.
The OS may prevent background clipboard access. A copy made elsewhere or an
offline device cannot be wiped remotely. A rejected authenticated refresh
invalidates local access. A connection error leaves the previous copy intact.

Biometrics are optional. A new enrollment uses a randomly generated device
secret to wrap a second copy, independent of the master password. On iOS
the secret lives in the device-only Keychain with current-set biometrics.
On Android a per-use biometric Keystore key wraps the secret. An enrollment
change requires master-password fallback. A successful sync discards the
biometric copy. Enable it again for the new snapshot. Neither the CLI agent
nor the OS credential index receives the unlocked vault.

## Generate framework bindings

Use a separate Go tools module so mobile build tools stay out of server
dependencies. Start at the repository root with Go 1.27.5. Both tools must
be on PATH. The same pinned revision generates the Java and Objective-C APIs.

```sh
repo="$PWD"
tools=$(mktemp -d)
cd "$tools"
go mod init local-check
go mod edit -replace keyfold="$repo"
version=v0.0.0-20261210021432-8278c22f72ca
go get keyfold/packages/mobile golang.org/x/mobile/bind@"$version"
go install golang.org/x/mobile/cmd/gobind@"$version"
go install golang.org/x/mobile/cmd/gomobile@"$version"
gomobile init
```

Generate each platform artifact on a matching development host from that
tools module. Frameworks, binaries and signing material are local artifacts.

### Android

Use Android SDK 36, NDK, JDK 17 or newer and Gradle 8.13. The Android Gradle
Plugin is pinned in [build.gradle](../apps/android/build.gradle).

```sh
gomobile bind -target=android -androidapi 30 -o "$repo/apps/android/Mobile.aar" keyfold/packages/mobile
gradle -p "$repo/apps/android" assembleDebug
```

### iOS

Use macOS with Xcode and XcodeGen. Select a development team and provision
both bundle IDs, the shared group and the AutoFill capability. If signing
requires another application group, change the entitlement and the shared
container identifier in LocalVault.m together.

```sh
gomobile bind -target=ios -iosversion=17.0 -o "$repo/apps/ios/Mobile.xcframework" keyfold/packages/mobile
cd "$repo/apps/ios"
xcodegen generate
```

## Validation boundaries

On synthetic accounts verify an ordinary login, a protected item, a partial
inventory, a stale edit and concurrent sign-out. Repeat a cold local unlock
with the server unreachable, changed biometrics, canceled verification,
backgrounding, clipboard replacement and server rejection. Verify AutoFill
separately on a supported application and browser. A generated binding or a
Java compilation alone cannot establish these platform behaviors.
