package app.keyfold;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.ClipData;
import android.content.ClipDescription;
import android.content.ClipboardManager;
import android.graphics.Insets;
import android.os.Bundle;
import android.os.CancellationSignal;
import android.os.Handler;
import android.os.Looper;
import android.os.PersistableBundle;
import android.text.InputType;
import android.util.AtomicFile;
import android.util.Base64;
import android.view.View;
import android.view.WindowInsets;
import android.view.WindowManager;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import java.io.File;
import java.io.FileOutputStream;
import java.security.SecureRandom;
import java.util.Arrays;
import java.util.Date;
import java.util.UUID;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

import mobile.Mobile;
import mobile.Vault;
import org.json.JSONArray;
import org.json.JSONObject;

public final class VaultActivity extends Activity {
    private final ExecutorService queue = Executors.newSingleThreadExecutor();
    private final Handler ui = new Handler(Looper.getMainLooper());
    private final Runnable timeout = () -> lock(false);
    private final Object storage = LocalVault.class;
    private volatile long generation;
    private Vault vault;
    private AtomicFile cache, biometric;
    private LinearLayout stack;
    private TextView status;
    private CancellationSignal prompt;
    private boolean online, busy;
    private String clipboardLabel;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        cache = new AtomicFile(new File(getNoBackupFilesDir(), "vault"));
        biometric = new AtomicFile(new File(getNoBackupFilesDir(), "unlock"));
        ScrollView scroll = new ScrollView(this);
        scroll.setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS);
        scroll.setImportantForContentCapture(View.IMPORTANT_FOR_CONTENT_CAPTURE_NO_EXCLUDE_DESCENDANTS);
        scroll.setOnApplyWindowInsetsListener((v, insets) -> {
            Insets bars = insets.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.ime());
            v.setPadding(bars.left, bars.top, bars.right, bars.bottom);
            return insets;
        });
        stack = new LinearLayout(this);
        stack.setOrientation(LinearLayout.VERTICAL);
        int padding = (int) (20 * getResources().getDisplayMetrics().density);
        stack.setPadding(padding, padding, padding, padding);
        scroll.addView(stack);
        setContentView(scroll);
        login();
    }

    private TextView text(String value) {
        TextView view = new TextView(this);
        view.setText(value);
        view.setTextSize(17);
        stack.addView(view);
        return view;
    }

    private EditText input(String hint, boolean secure) {
        EditText field = new EditText(this);
        field.setHint(hint);
        field.setSaveEnabled(false);
        field.setSingleLine();
        field.setInputType(InputType.TYPE_CLASS_TEXT | (secure ? InputType.TYPE_TEXT_VARIATION_PASSWORD : InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS));
        stack.addView(field);
        return field;
    }

    private void button(String label, Runnable action) {
        Button view = new Button(this);
        view.setText(label);
        view.setAllCaps(false);
        view.setOnClickListener(v -> { if (!busy) action.run(); });
        stack.addView(view);
    }

    private void screen() {
        stack.removeAllViews();
        text("Keyfold").setTextSize(28);
        status = text("");
    }

    private String origin() { return getSharedPreferences(LocalVault.SETTINGS, MODE_PRIVATE).getString("origin", ""); }

    private void login() {
        screen();
        EditText server = input("https://vault.example", false);
        server.setText(origin());
        server.setEnabled(!cache.exists());
        EditText master = input("Master password", true);
        EditText factor = input("Verification code, if enabled", true);
        if (cache.exists()) {
            button("Unlock offline", () -> {
                String password = master.getText().toString();
                master.setText("");
                start(origin(), password, "", false, null);
            });
            if (biometric.exists()) button("Unlock with biometrics", () -> authorize(false));
            button("Remove local copy", this::confirmRemoval);
        }
        button("Sign in and sync", () -> {
            String password = master.getText().toString(), code = factor.getText().toString();
            master.setText(""); factor.setText("");
            start(server.getText().toString().trim(), password, code, true, null);
        });
    }

    private interface Job { Runnable execute() throws Exception; }
    private void perform(Job job) {
        if (busy) return;
        busy = true;
        status.setText("Working…");
        long session = generation;
        queue.execute(() -> {
            try {
                Runnable finish = job.execute();
                ui.post(() -> {
                    if (generation != session) return;
                    busy = false; status.setText(""); finish.run();
                });
            } catch (Exception error) {
                ui.post(() -> {
                    if (generation != session) return;
                    busy = false;
                    if (vault != null && vault.rejected()) lock(true);
                    status.setText("Operation failed. Check credentials and connection. Sync before retrying an edit.");
                });
            }
        });
    }

    private static void write(AtomicFile file, byte[] bytes) throws Exception {
        FileOutputStream out = file.startWrite();
        try { out.write(bytes); file.finishWrite(out); }
        catch (Exception e) { file.failWrite(out); throw e; }
    }

    private void commit(Vault target, String server, long session) throws Exception {
        byte[] copy = target.sync();
        synchronized (storage) {
            if (generation != session) throw new IllegalStateException();
            biometric.delete();
            if (!getSharedPreferences(LocalVault.SETTINGS, MODE_PRIVATE).edit().putString("origin", server).commit()) throw new IllegalStateException();
            write(cache, copy);
        }
    }

    private void start(String server, String password, String code, boolean connect, byte[] device) {
        long session = generation;
        perform(() -> {
            Vault next = Mobile.newVault(server);
            try {
                if (connect) {
                    next.signIn(password, code);
                    commit(next, server, session);
                } else next.unlock(device == null ? cache.readFully() : device, password);
                if (generation != session) throw new IllegalStateException();
                return () -> {
                    vault = next; online = connect; onUserInteraction(); list("");
                };
            } catch (Exception error) {
                boolean rejected = next.rejected();
                next.lock();
                if (rejected) ui.post(() -> { if (generation == session) lock(true); });
                throw error;
            }
        });
    }

    private void list(String query) {
        screen();
        Vault active = vault;
        status.setText((online ? "Synced " : "Read only • ") + new Date(active.lastSync() * 1000)
                + " • Unreadable: " + active.unreadable());
        EditText search = input("Search", false);
        search.setText(query);
        button("Search", () -> list(search.getText().toString()));
        if (online) button("Add or update login", this::editLogin);
        if (online) button("Sync", () -> {
            long session = generation;
            perform(() -> { commit(active, origin(), session); return () -> list(query); });
        });
        button("Enable biometric unlock", () -> authorize(true));
        button("Lock", () -> lock(false));
        button("Sign out and remove local copy", this::confirmRemoval);
        try {
            JSONArray rows = new JSONArray(active.search(query));
            for (int i = 0; i < rows.length(); i++) {
                JSONObject row = rows.getJSONObject(i);
                if (row.getBoolean("Archived") || row.getString("Kind").equals("project")) continue;
                button(row.getString("Name"), () -> detail(row));
            }
        } catch (Exception error) { lock(false); }
    }

    private void editLogin() {
        screen();
        Vault active = vault;
        EditText url = input("https://website.example", false);
        EditText username = input("Username", false);
        button("Review destination", () -> {
            String service = url.getText().toString().trim();
            String user = username.getText().toString();
            perform(() -> {
                String target = active.saveTarget(service, user);
                return () -> {
                    screen();
                    text("Vault: " + origin());
                    text(service);
                    text(user);
                    EditText password = input("New password", true);
                    button(target.equals("new") ? "Create login" : "Update matching login", () -> {
                        String value = take(password);
                        if (value.isEmpty()) return;
                        long session = generation;
                        perform(() -> {
                            active.saveLogin(service, user, value, target);
                            commit(active, origin(), session);
                            return () -> list("");
                        });
                    });
                    button("Cancel", () -> list(""));
                };
            });
        });
        button("Cancel", () -> list(""));
    }

    private void detail(JSONObject row) {
        screen();
        Vault active = vault;
        String id = row.optString("ID");
        text(row.optString("Name"));
        EditText verification = row.optBoolean("Reprompt") ? input("Master password", true) : null;
        for (String field : new String[]{"value", "username", "note", "totp"}) {
            button("Copy " + field, () -> {
                String pw = take(verification);
                perform(() -> {
                    String value = field.equals("totp") ? active.code(id, System.currentTimeMillis() / 1000, pw)
                            : new JSONObject(active.read(id, pw)).getString(field);
                    if (value.isEmpty()) throw new IllegalArgumentException();
                    return () -> copy(value);
                });
            });
        }
        if (online && Arrays.asList("login","token","note").contains(row.optString("Kind"))) {
            EditText replacement = input("New value", true);
            button("Save new value", () -> {
                String value = take(replacement), pw = take(verification);
                if (value.isEmpty()) return;
                long session = generation;
                perform(() -> {
                    active.updateValue(id, value, pw);
                    commit(active, origin(), session);
                    return () -> list("");
                });
            });
        }
        button("Back to vault", () -> list(""));
        button("Lock", () -> lock(false));
    }

    private static String take(EditText field) {
        if (field == null) return "";
        String value = field.getText().toString();
        field.setText("");
        return value;
    }

    private void copy(String value) {
        clipboardLabel = UUID.randomUUID().toString();
        ClipData data = ClipData.newPlainText(clipboardLabel, value);
        PersistableBundle extras = new PersistableBundle();
        extras.putBoolean(ClipDescription.EXTRA_IS_SENSITIVE, true);
        data.getDescription().setExtras(extras);
        getSystemService(ClipboardManager.class).setPrimaryClip(data);
        String label = clipboardLabel;
        ui.postDelayed(() -> { if (label.equals(clipboardLabel)) clearClipboard(); }, 30000);
        status.setText("Copied");
    }

    private void clearClipboard() {
        ClipboardManager clipboard = getSystemService(ClipboardManager.class);
        ClipDescription current = clipboard.getPrimaryClipDescription();
        if (clipboardLabel != null && current != null && clipboardLabel.equals(current.getLabel())) clipboard.clearPrimaryClip();
        clipboardLabel = null;
    }

    private void authorize(boolean enroll) {
        long session = generation;
        Vault active = vault;
        try {
            byte[] stored = enroll ? null : biometric.readFully();
            byte[] iv = enroll ? null : Arrays.copyOfRange(stored, 0, 12);
            busy = true;
            prompt = DeviceUnlock.authorize(this, iv, cipher -> {
                if (session != generation) return;
                busy = false;
                if (enroll) perform(() -> {
                    byte[] random = new byte[32];
                    new SecureRandom().nextBytes(random);
                    String secret = Base64.encodeToString(random, Base64.NO_WRAP);
                    byte[] wrapped = cipher.doFinal(random);
                    byte[] snapshot = active.deviceCopy(secret);
                    byte[] output = new byte[12 + wrapped.length + snapshot.length];
                    System.arraycopy(cipher.getIV(), 0, output, 0, 12);
                    System.arraycopy(wrapped, 0, output, 12, wrapped.length);
                    System.arraycopy(snapshot, 0, output, 12 + wrapped.length, snapshot.length);
                    synchronized (storage) {
                        if (session == generation) write(biometric, output);
                    }
                    return () -> status.setText("Biometrics enabled until the next sync");
                });
                else {
                    try {
                        byte[] random = cipher.doFinal(stored, 12, 48);
                        start(origin(), Base64.encodeToString(random, Base64.NO_WRAP), "", false,
                                Arrays.copyOfRange(stored, 60, stored.length));
                    } catch (Exception error) { failedPrompt(session); }
                }
            }, () -> failedPrompt(session));
        } catch (Exception error) { failedPrompt(session); }
    }

    private void failedPrompt(long session) {
        if (session != generation) return;
        busy = false;
        status.setText("Biometric unlock unavailable. Use the master password.");
    }

    @Override public void onUserInteraction() {
        super.onUserInteraction();
        ui.removeCallbacks(timeout);
        ui.postDelayed(timeout, 300000);
    }

    private void confirmRemoval() {
        long session = generation;
        new AlertDialog.Builder(this).setTitle("Remove the offline vault?")
                .setMessage("You will need the server to sign in again.")
                .setNegativeButton("Cancel", null)
                .setPositiveButton("Remove", (dialog, which) -> {
                    if (generation == session) lock(true);
                }).show();
    }

    private void lock(boolean erase) {
        synchronized (storage) {
            generation++;
            if (erase) {
                cache.delete(); biometric.delete();
                getSharedPreferences(LocalVault.SETTINGS, MODE_PRIVATE).edit().clear().apply();
                try { DeviceUnlock.remove(); } catch (Exception ignored) { /* Device copy was removed. */ }
            }
        }
        if (prompt != null) prompt.cancel();
        if (vault != null) vault.lock();
        vault = null;
        busy = false; online = false;
        clearClipboard();
        ui.removeCallbacks(timeout);
        login();
    }

    @Override protected void onStop() { lock(false); super.onStop(); }
    @Override protected void onDestroy() { queue.shutdownNow(); super.onDestroy(); }
}
