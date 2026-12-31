# Desktop client preview

The desktop launcher opens the existing Keyfold PWA in a separate system Chromium application window. It does not expose native APIs to the server or install a background service. It inherits the browser's TLS validation, sandbox, passkey support and update mechanism. We prefer this to shipping another browser engine or granting a remote page filesystem access.

Each named account has a separate browser user data directory, including cookies, encrypted offline storage, settings and service worker. Account names are local aliases, not owner identities. The launcher accepts only HTTPS origins without a path, query, user information or fragment. A name cannot be silently moved to another host. The launcher never imports existing browser profiles or changes CLI or SSH sockets.

The initial targets are Chrome or Chromium on Linux, Chrome on macOS and Edge on Windows. Local packages are unsigned development artifacts. Cross-compilation alone does not establish support. Native biometrics, screen lock events, notarization, distribution signing and real graphical installation tests require platform verification.

## Install and update

From the checkout root, run `python3 apps/desktop/package.py` with Go and Python 3.11 or later. This creates ZIP archives for amd64 and arm64 on each target and `bin/desktop/SHA256SUMS`. Verify with `sha256sum -c SHA256SUMS` from that directory, `shasum -a 256` on macOS, or `Get-FileHash -Algorithm SHA256` on Windows. The local checksums detect damaged files. They do not authenticate a third party. Build from a trusted checkout and keep platform protections enabled. No signed release is available.

Extract the archive into a private directory. Use the resulting executable directly or put that directory on PATH. Replace the executable with a verified newer version to upgrade. Keep the profile directory in the OS user configuration folder. On Windows this is under AppData, on macOS under Application Support and on Linux under XDG_CONFIG_HOME or ~/.config. The subdirectory is KeyfoldDesktop.

## Launch and switch

```sh
keyfold-desktop add personal https://vault.example.test
keyfold-desktop add work https://work.example.test
keyfold-desktop list
keyfold-desktop open personal
```

Choose the trusted server yourself. Verify the origin and sign in. Enable the encrypted offline copy in Settings on a trusted device and wait for the first successful sync. An application window may still report browser display mode. Check local readiness before relying on disconnected access. Search, copy, verification codes, online editing, read-only disconnected access and idle locking use the same web client.

Lock the active window in Keyfold before switching with `keyfold-desktop open work`. Opening another profile does not lock or sign out the first one. Each profile is independent. A workstation lock is not yet a verified vault lock. Use the master password where platform unlock is unavailable.

## Remove

Resolve pending edits and sign out inside the chosen account before removing local access. Close that account's windows. Use `keyfold-desktop detach work` to remove its launcher entry. This never deletes the browser profile. Adding the same name and origin restores access to the retained profile, including pending work. To uninstall, remove the verified executable and any shortcuts. Do not remove a profile that still has unsynchronized edits.
