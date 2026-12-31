package app.keyfold;

import android.content.Context;
import android.util.AtomicFile;
import java.io.File;
import java.lang.ref.WeakReference;
import java.security.MessageDigest;
import mobile.Mobile;
import mobile.Vault;

/** The provider never receives the app's active authenticated session. */
final class LocalVault {
    static final String SETTINGS = "keyfold";
    private static WeakReference<Vault> selected = new WeakReference<>(null);
    private static byte[] revision;

    private static byte[] read(Context context) throws Exception {
        return new AtomicFile(new File(context.getNoBackupFilesDir(), "vault")).readFully();
    }

    static Vault unlock(Context context, String password) throws Exception {
        byte[] copy;
        Vault vault;
        synchronized (LocalVault.class) {
            String origin = context.getSharedPreferences(SETTINGS, Context.MODE_PRIVATE).getString("origin", "");
            vault = Mobile.newVault(origin);
            copy = read(context);
        }
        vault.unlock(copy, password);
        synchronized (LocalVault.class) {
            selected = new WeakReference<>(vault);
            revision = MessageDigest.getInstance("SHA-256").digest(copy);
            if (!isCurrent(context, vault)) {
                vault.lock();
                throw new IllegalStateException();
            }
        }
        return vault;
    }

    static synchronized void replace(Context context, Vault vault, byte[] snapshot) throws Exception {
        if (!isCurrent(context, vault)) throw new IllegalStateException();
        new AtomicFile(new File(context.getNoBackupFilesDir(), "unlock")).delete();
        DeviceUnlock.remove();
        AtomicFile file = new AtomicFile(new File(context.getNoBackupFilesDir(), "vault"));
        java.io.FileOutputStream out = file.startWrite();
        try { out.write(snapshot); file.finishWrite(out); }
        catch (Exception failure) { file.failWrite(out); throw failure; }
    }

    static synchronized boolean isCurrent(Context context, Vault vault) {
        try {
            return selected.get() == vault && vault.lastSync() > 0 &&
                    MessageDigest.isEqual(revision, MessageDigest.getInstance("SHA-256").digest(read(context)));
        } catch (Exception unavailable) {
            return false;
        }
    }
}
