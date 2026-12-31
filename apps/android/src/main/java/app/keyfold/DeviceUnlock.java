package app.keyfold;

import android.app.Activity;
import android.hardware.biometrics.BiometricManager;
import android.hardware.biometrics.BiometricPrompt;
import android.os.CancellationSignal;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;

import java.security.KeyStore;
import java.util.function.Consumer;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

/** A per-use biometric key. Losing it never prevents master-password unlock. */
final class DeviceUnlock {
    private static final String ALIAS = "keyfold.device.v1";

    private static KeyStore store() throws Exception {
        KeyStore store = KeyStore.getInstance("AndroidKeyStore");
        store.load(null);
        return store;
    }

    static void remove() throws Exception {
        store().deleteEntry(ALIAS);
    }

    static CancellationSignal authorize(Activity owner, byte[] iv, Consumer<Cipher> success, Runnable fail) throws Exception {
        Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
        if (iv == null) {
            remove();
            KeyGenerator generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore");
            generator.init(new KeyGenParameterSpec.Builder(ALIAS,
                    KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                    .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                    .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                    .setUserAuthenticationRequired(true)
                    .setUserAuthenticationParameters(0, KeyProperties.AUTH_BIOMETRIC_STRONG)
                    .setInvalidatedByBiometricEnrollment(true).build());
            cipher.init(Cipher.ENCRYPT_MODE, generator.generateKey());
        } else {
            SecretKey key = (SecretKey) store().getKey(ALIAS, null);
            cipher.init(Cipher.DECRYPT_MODE, key, new GCMParameterSpec(128, iv));
        }
        CancellationSignal cancel = new CancellationSignal();
        BiometricPrompt prompt = new BiometricPrompt.Builder(owner)
                .setTitle(iv == null ? "Enable biometric unlock" : "Unlock Keyfold")
                .setAllowedAuthenticators(BiometricManager.Authenticators.BIOMETRIC_STRONG)
                .setNegativeButton("Cancel", owner.getMainExecutor(), (dialog, which) -> fail.run())
                .build();
        prompt.authenticate(new BiometricPrompt.CryptoObject(cipher), cancel, owner.getMainExecutor(),
            new BiometricPrompt.AuthenticationCallback() {
                @Override public void onAuthenticationSucceeded(BiometricPrompt.AuthenticationResult result) {
                    success.accept(result.getCryptoObject().getCipher());
                }
                @Override public void onAuthenticationError(int code, CharSequence error) { fail.run(); }
            });
        return cancel;
    }
}
