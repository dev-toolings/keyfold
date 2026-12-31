package app.keyfold;

import android.app.PendingIntent;
import android.app.assist.AssistStructure;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.pm.Signature;
import android.content.pm.verify.domain.DomainVerificationManager;
import android.content.pm.verify.domain.DomainVerificationUserState;
import android.os.Build;
import android.os.CancellationSignal;
import android.service.autofill.FillCallback;
import android.service.autofill.FillRequest;
import android.service.autofill.FillResponse;
import android.service.autofill.SaveCallback;
import android.service.autofill.SaveInfo;
import android.service.autofill.SaveRequest;
import android.view.View;
import android.view.autofill.AutofillId;
import android.widget.RemoteViews;

import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.Locale;
import java.util.UUID;

/** Offer a locked picker. Only the OS-approved save callback reads form values. */
public final class AutofillService extends android.service.autofill.AutofillService {
    static RemoteViews label(Context context, String text) {
        RemoteViews view = new RemoteViews(context.getPackageName(), android.R.layout.simple_list_item_1);
        view.setTextViewText(android.R.id.text1, text);
        return view;
    }

    private static final class Form {
        AssistStructure.ViewNode userNode, passNode;
        AutofillId username, password, code;
        String host;
        int remaining = 1000;

        boolean inspect(AssistStructure.ViewNode node, int depth) {
            if (--remaining < 0 || depth > 40) return false;
            if (node.getWebDomain() != null) {
                if (!"https".equals(node.getWebScheme())) return false;
                String next = node.getWebDomain().toLowerCase(Locale.ROOT);
                if (!next.matches("[a-z0-9.-]+") || host != null && !host.equals(next)) return false;
                host = next;
            }
            String[] hints = node.getAutofillHints();
            if (hints != null && node.getVisibility() == View.VISIBLE && node.isEnabled()
                    && node.getAutofillType() == View.AUTOFILL_TYPE_TEXT && node.getAutofillId() != null) {
                for (String hint : hints) {
                    AutofillId id = node.getAutofillId();
                    if (View.AUTOFILL_HINT_USERNAME.equals(hint) || View.AUTOFILL_HINT_EMAIL_ADDRESS.equals(hint)) {
                        if (username != null && !username.equals(id)) return false;
                        username = id;
                        userNode = node;
                    } else if (View.AUTOFILL_HINT_PASSWORD.equals(hint)) {
                        if (password != null) return false;
                        password = id;
                        passNode = node;
                    } else if ("oneTimeCode".equals(hint) || "one-time-code".equals(hint)) {
                        if (code != null) return false;
                        code = id;
                    }
                }
            }
            for (int i = 0; i < node.getChildCount(); i++)
                if (!inspect(node.getChildAt(i), depth + 1)) return false;
            return true;
        }
    }

    static String verifiedService(Context context, String pkg, String host) throws Exception {
        if (context.getPackageName().equals(pkg)) return null;
        if (host != null) {
            // A webDomain supplied by a view alone never establishes an association.
            if (Build.VERSION.SDK_INT < 31) return null;
            DomainVerificationUserState state = context.getSystemService(DomainVerificationManager.class)
                    .getDomainVerificationUserState(pkg);
            if (state == null || state.getHostToStateMap().getOrDefault(host, 0)
                    != DomainVerificationUserState.DOMAIN_STATE_VERIFIED) return null;
            return "https://" + host;
        }
        Signature[] signers = context.getPackageManager().getPackageInfo(pkg, PackageManager.GET_SIGNING_CERTIFICATES)
                .signingInfo.getApkContentsSigners();
        if (signers.length != 1) return null;
        byte[] digest = MessageDigest.getInstance("SHA-256").digest(signers[0].toByteArray());
        StringBuilder pin = new StringBuilder();
        for (byte b : digest) pin.append(String.format(Locale.ROOT, "%02x", b & 255));
        return "androidapp://" + pin + "@" + pkg;
    }

    private FillResponse response(FillRequest request) throws Exception {
        AssistStructure structure = request.getFillContexts().get(request.getFillContexts().size() - 1).getStructure();
        String pkg = structure.getActivityComponent().getPackageName();
        Form form = new Form();
        if (structure.getWindowNodeCount() != 1 || !form.inspect(structure.getWindowNodeAt(0).getRootViewNode(), 0)) return null;
        if ((form.password == null) == (form.code == null)) return null;
        AutofillId target = form.code == null ? form.password : form.code;
        if (target.equals(form.username)) return null;
        String service = verifiedService(this, pkg, form.host);
        if (service == null) return null;

        ArrayList<AutofillId> fields = new ArrayList<>();
        fields.add(target);
        if (form.code == null && form.username != null) fields.add(form.username);
        Intent open = new Intent(this, AutofillActivity.class)
                .setIdentifier(UUID.randomUUID().toString()).putExtra("pkg", pkg)
                .putExtra("host", form.host).putExtra("service", service)
                .putExtra("code", form.code != null).putParcelableArrayListExtra("fields", fields);
        PendingIntent action = PendingIntent.getActivity(this, 0, open,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_ONE_SHOT);
        AutofillId[] ids = fields.toArray(new AutofillId[0]);
        FillResponse.Builder builder = new FillResponse.Builder().setAuthentication(ids,
                action.getIntentSender(), label(this, "Choose in Keyfold"));
        if (fields.size() == 2) builder.setSaveInfo(new SaveInfo.Builder(
                SaveInfo.SAVE_DATA_TYPE_USERNAME | SaveInfo.SAVE_DATA_TYPE_PASSWORD, ids)
                .setDescription("Review the account, then confirm online in Keyfold.").build());
        return builder.build();
    }

    @Override public void onFillRequest(FillRequest request, CancellationSignal cancellation, FillCallback callback) {
        FillResponse result = null;
        try { if (!cancellation.isCanceled()) result = response(request); }
        catch (Exception unavailable) { /* Refuse incomplete or unverified requests. */ }
        if (!cancellation.isCanceled()) callback.onSuccess(result);
    }

    @Override public void onSaveRequest(SaveRequest request, SaveCallback callback) {
        try {
            AssistStructure structure = request.getFillContexts().get(request.getFillContexts().size() - 1).getStructure();
            String pkg = structure.getActivityComponent().getPackageName();
            Form form = new Form();
            if (structure.getWindowNodeCount() != 1 || !form.inspect(structure.getWindowNodeAt(0).getRootViewNode(), 0)
                    || form.code != null || form.username == null || form.password == null || form.username.equals(form.password))
                throw new IllegalArgumentException();
            String service = verifiedService(this, pkg, form.host);
            if (service == null) throw new IllegalArgumentException();
            // Values are read only after the user accepts Android's SaveInfo prompt.
            String user = form.userNode.getAutofillValue().getTextValue().toString();
            String value = form.passNode.getAutofillValue().getTextValue().toString();
            if (user.isEmpty() || value.isEmpty()) throw new IllegalArgumentException();
            callback.onSuccess(AutofillSaveActivity.review(this, pkg, form.host, service, user, value));
        } catch (Exception unavailable) {
            callback.onFailure("Open Keyfold to edit the login online.");
        }
    }
}
