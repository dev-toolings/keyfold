package app.keyfold;

import android.app.Activity;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.IntentSender;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.text.InputType;
import android.view.View;
import android.view.WindowManager;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

import java.util.UUID;
import java.util.concurrent.atomic.AtomicReference;
import mobile.Vault;

/** Explicit two-step consent. No secrets in intents, saved state or on disk. */
public final class AutofillSaveActivity extends Activity {
    private static final class Offer {
        final String id = UUID.randomUUID().toString();
        final String pkg, host, service, user, value;
        Offer(String pkg, String host, String service, String user, String value) {
            this.pkg = pkg; this.host = host; this.service = service; this.user = user; this.value = value;
        }
    }
    private static final AtomicReference<Offer> pending = new AtomicReference<>();
    private volatile Vault vault;
    private volatile boolean stopped;
    private Offer offer;

    static IntentSender review(Context context, String pkg, String host, String service, String user, String value) {
        Offer request = new Offer(pkg, host, service, user, value);
        pending.set(request);
        String id = request.id;
        new Handler(Looper.getMainLooper()).postDelayed(() ->
                pending.updateAndGet(current -> current != null && id.equals(current.id) ? null : current), 60000);
        Intent intent = new Intent(context, AutofillSaveActivity.class).setIdentifier(request.id);
        return PendingIntent.getActivity(context, 0, intent,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_ONE_SHOT).getIntentSender();
    }

    private EditText secret(LinearLayout stack, String label) {
        EditText input = new EditText(this);
        input.setHint(label);
        input.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_PASSWORD);
        input.setSaveEnabled(false);
        stack.addView(input);
        return input;
    }

    @Override protected void onCreate(Bundle state) {
        super.onCreate(state);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        Offer request = pending.get();
        if (state != null || request == null || !request.id.equals(getIntent().getIdentifier())
                || !pending.compareAndSet(request, null)) { finish(); return; }
        offer = request;
        LinearLayout stack = new LinearLayout(this);
        stack.setOrientation(LinearLayout.VERTICAL);
        stack.setFitsSystemWindows(true);
        stack.setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS);
        stack.setImportantForContentCapture(View.IMPORTANT_FOR_CONTENT_CAPTURE_NO_EXCLUDE_DESCENDANTS);
        setContentView(stack);
        TextView status = new TextView(this);
        String origin = getSharedPreferences(LocalVault.SETTINGS, MODE_PRIVATE).getString("origin", "");
        status.setText("Save to " + origin + "\n" + request.service + "\n" + request.user);
        stack.addView(status);
        EditText master = secret(stack, "Master password");
        EditText factor = secret(stack, "Verification code if required");
        Button action = new Button(this);
        action.setText("Sign in and review");
        stack.addView(action);
        Button cancel = new Button(this);
        cancel.setText("Cancel");
        cancel.setOnClickListener(v -> finish());
        stack.addView(cancel);
        action.setOnClickListener(v -> {
            String password = master.getText().toString(), code = factor.getText().toString();
            master.setText(""); factor.setText("");
            action.setEnabled(false);
            new Thread(() -> {
                try {
                    Vault active = LocalVault.unlock(this, password);
                    vault = active;
                    if (stopped) { active.lock(); return; }
                    active.signIn(password, code);
                    active.sync();
                    String target = active.saveTarget(request.service, request.user);
                    runOnUiThread(() -> {
                        if (stopped) return;
                        master.setVisibility(View.GONE); factor.setVisibility(View.GONE);
                        action.setText(target.equals("new") ? "Confirm new login" : "Confirm password update");
                        action.setEnabled(true);
                        action.setOnClickListener(button -> {
                            action.setEnabled(false);
                            new Thread(() -> save(active, target, status)).start();
                        });
                    });
                } catch (Exception failure) { failed(status); }
            }).start();
        });
        stack.postDelayed(this::finish, 90000);
    }

    private void save(Vault active, String target, TextView status) {
        try {
            Offer current = offer;
            if (current == null || !current.service.equals(AutofillService.verifiedService(this, current.pkg, current.host))
                    || !LocalVault.isCurrent(this, active) || stopped) throw new IllegalStateException();
            active.saveLogin(current.service, current.user, current.value, target);
            LocalVault.replace(this, active, active.sync());
            runOnUiThread(this::finish);
        } catch (Exception failure) { failed(status); }
    }

    private void failed(TextView status) {
        runOnUiThread(() -> status.setText("Unable to confirm the save. Sync in Keyfold before retrying."));
    }

    @Override protected void onStop() {
        stopped = true;
        if (vault != null) vault.lock();
        offer = null;
        finish();
        super.onStop();
    }
}
