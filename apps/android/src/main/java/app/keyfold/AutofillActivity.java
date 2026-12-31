package app.keyfold;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;
import android.service.autofill.Dataset;
import android.service.autofill.FillResponse;
import android.text.InputType;
import android.view.View;
import android.view.WindowManager;
import android.view.autofill.AutofillId;
import android.view.autofill.AutofillManager;
import android.view.autofill.AutofillValue;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import java.util.ArrayList;
import mobile.Vault;
import org.json.JSONArray;
import org.json.JSONObject;

/** One authenticated selection per OS request, with no background session. */
public final class AutofillActivity extends Activity {
    private Vault vault;
    private LinearLayout stack;
    private String service;
    private boolean codes;
    private boolean canceled;

    @Override protected void onCreate(Bundle state) {
        super.onCreate(state);
        setResult(RESULT_CANCELED);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        service = getIntent().getStringExtra("service");
        codes = getIntent().getBooleanExtra("code", false);
        if (service == null || state != null) { finish(); return; }
        ScrollView root = new ScrollView(this);
        root.setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS);
        root.setImportantForContentCapture(View.IMPORTANT_FOR_CONTENT_CAPTURE_NO_EXCLUDE_DESCENDANTS);
        root.setFitsSystemWindows(true);
        stack = new LinearLayout(this);
        stack.setOrientation(LinearLayout.VERTICAL);
        int p = (int) (24 * getResources().getDisplayMetrics().density);
        stack.setPadding(p, p, p, p);
        root.addView(stack);
        setContentView(root);
        TextView destination = new TextView(this);
        destination.setText((codes ? "Verification code for " : "Sign in to ") + service);
        stack.addView(destination);
        EditText password = new EditText(this);
        password.setHint("Master password");
        password.setSaveEnabled(false);
        password.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_PASSWORD);
        stack.addView(password);
        Button unlock = new Button(this);
        unlock.setText("Unlock Keyfold");
        stack.addView(unlock);
        Button cancel = new Button(this);
        cancel.setText("Cancel");
        cancel.setOnClickListener(v -> finish());
        stack.addView(cancel);
        unlock.setOnClickListener(v -> {
            String secret = password.getText().toString();
            password.setText("");
            unlock.setEnabled(false);
            new Thread(() -> {
                try {
                    Vault active = LocalVault.unlock(this, secret);
                    runOnUiThread(() -> {
                        if (canceled || isFinishing()) { active.lock(); return; }
                        vault = active;
                        password.setVisibility(View.GONE);
                        unlock.setVisibility(View.GONE);
                        list();
                    });
                } catch (Exception unavailable) {
                    runOnUiThread(() -> { password.setError("Unable to unlock the local copy."); unlock.setEnabled(true); });
                }
            }).start();
        });
        root.postDelayed(this::finish, 60000);
    }

    private void list() {
        try {
            JSONArray rows = new JSONArray(vault.candidates(service, codes));
            if (rows.length() == 0) {
                TextView empty = new TextView(this);
                empty.setText("No matching account");
                stack.addView(empty);
            }
            for (int i = 0; i < rows.length(); i++) {
                JSONObject row = rows.getJSONObject(i);
                Button choose = new Button(this);
                choose.setAllCaps(false);
                choose.setText(row.getString("Name") + " • " + row.getString("Username"));
                choose.setOnClickListener(v -> select(row));
                stack.addView(choose);
            }
        } catch (Exception unavailable) { finish(); }
    }

    private void select(JSONObject row) {
        try {
            String verified = AutofillService.verifiedService(this, getIntent().getStringExtra("pkg"), getIntent().getStringExtra("host"));
            if (canceled || !service.equals(verified) || !LocalVault.isCurrent(this, vault)) return;
            ArrayList<AutofillId> fields = getIntent().getParcelableArrayListExtra("fields");
            String value = vault.fill(service, row.getString("ID"), codes);
            Dataset.Builder result = new Dataset.Builder(AutofillService.label(this, "Fill selected account"))
                    .setValue(fields.get(0), AutofillValue.forText(value));
            if (!codes && fields.size() == 2) result.setValue(fields.get(1), AutofillValue.forText(row.getString("Username")));
            FillResponse response = new FillResponse.Builder().addDataset(result.build()).build();
            setResult(RESULT_OK, new Intent().putExtra(AutofillManager.EXTRA_AUTHENTICATION_RESULT, response));
        } catch (Exception unavailable) { setResult(RESULT_CANCELED); }
        finally { finish(); }
    }

    @Override protected void onStop() {
        canceled = true;
        if (vault != null) vault.lock();
        finish();
        super.onStop();
    }
}
