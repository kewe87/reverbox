package app.techo5.panel;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;
import android.text.InputType;
import android.util.Log;
import android.view.View;
import android.view.WindowManager;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.Switch;
import android.widget.TextView;

/**
 * The start page's settings on the tablet: its address, full screen and keeping the screen awake.
 * Opened from the launcher, from the app's page in Android's settings, or from the gear on the panel
 * while the page is put aside. It takes nothing from the intent that starts it.
 */
public class HomeSettingsActivity extends Activity {
    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        getWindow().setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE);
        setTitle("Panel start page");
        if (!Compat.unlocked(this)) {
            finish();
            return;
        }
        final HomeSettings now = HomeSettings.read(this);
        if (now.kiosk && !now.pin.isEmpty()) askPin(now);
        else show(now);
    }

    /** In kiosk mode with a PIN, the settings open for it only. */
    private void askPin(final HomeSettings now) {
        LinearLayout rows = column();
        rows.addView(text("PIN"));
        final EditText typed = pinField("");
        rows.addView(typed);
        Button ok = new Button(this);
        ok.setText("Open");
        ok.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                if (HomeRules.pinLets(now.pin, typed.getText().toString())) show(now);
                else typed.setText("");
            }
        });
        rows.addView(ok);
        setContentView(rows);
    }

    private EditText pinField(String pin) {
        EditText e = new EditText(this);
        e.setSingleLine(true);
        e.setInputType(InputType.TYPE_CLASS_NUMBER | InputType.TYPE_NUMBER_VARIATION_PASSWORD);
        e.setText(pin);
        return e;
    }

    private LinearLayout column() {

        LinearLayout rows = new LinearLayout(this);
        rows.setOrientation(LinearLayout.VERTICAL);
        int pad = Math.round(24 * getResources().getDisplayMetrics().density);
        rows.setPadding(pad, pad, pad, pad);
        return rows;
    }

    private void show(HomeSettings now) {
        LinearLayout rows = column();
        rows.addView(text("Address of the start page. Empty: no start page, the panel as it was."));
        final EditText url = new EditText(this);
        url.setSingleLine(true);
        url.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI);
        url.setHint("https://... or http:// on the home network");
        url.setText(now.url);
        rows.addView(url);

        final Switch full = toggle("Full screen", now.fullscreen);
        rows.addView(full);
        final Switch awake = toggle("Keep the screen awake", now.keepAwake);
        rows.addView(awake);

        final Switch kiosk = toggle("Kiosk mode", now.kiosk);
        rows.addView(kiosk);
        final boolean owner = PanelActions.isOwner(this);
        rows.addView(text((owner
                ? "The app is device owner: kiosk mode locks the tablet to the panel."
                : "Without device owner: full screen, Back leads nowhere, and Home leads back here only where"
                        + " Reverbox is the home app.")
                + " The way out: hold the top left corner for three seconds."));
        if (!owner) {
            Button home = new Button(this);
            home.setText("Choose the home app");
            home.setOnClickListener(new View.OnClickListener() {
                @Override
                public void onClick(View v) {
                    try {
                        startActivity(new Intent(android.provider.Settings.ACTION_HOME_SETTINGS));
                    } catch (RuntimeException e) {
                        Log.w("techo5-panel", "no home app setting: " + e.getMessage());
                    }
                }
            });
            rows.addView(home);
        }
        rows.addView(text("PIN for these settings in kiosk mode (empty: none)"));
        final EditText pin = pinField(now.pin);
        rows.addView(pin);
        if (owner) {
            Button release = new Button(this);
            release.setText("Give up device owner");
            release.setOnClickListener(new View.OnClickListener() {
                @Override
                public void onClick(View v) {
                    PanelActions.releaseOwner(HomeSettingsActivity.this);
                    ControlLink.offerActions();
                    finish();
                }
            });
            rows.addView(release);
        }

        final TextView wrong = text("Not an address it can be: https, or http for a host on the home network,"
                + " without a user name.");
        wrong.setTextColor(0xffff6060);
        wrong.setVisibility(View.GONE);
        rows.addView(wrong);

        Button save = new Button(this);
        save.setText("Save");
        save.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                if (!HomeSettings.save(HomeSettingsActivity.this, url.getText().toString(), full.isChecked(),
                        awake.isChecked())) {
                    wrong.setVisibility(View.VISIBLE);
                    return;
                }
                HomeSettings.saveKiosk(HomeSettingsActivity.this, kiosk.isChecked(), pin.getText().toString());
                WebHome.changed();
                finish();
            }
        });
        rows.addView(save);
        rows.addView(text("The page shows while the panel would show only its clock. Back puts it aside for the"
                + " panel's screen, and brings it back."));

        ScrollView scroll = new ScrollView(this);
        scroll.addView(rows);
        setContentView(scroll);
    }

    private TextView text(String words) {
        TextView t = new TextView(this);
        t.setText(words);
        t.setTextSize(16);
        t.setPadding(0, 16, 0, 16);
        return t;
    }

    private Switch toggle(String words, boolean on) {
        Switch s = new Switch(this);
        s.setText(words);
        s.setTextSize(18);
        s.setChecked(on);
        s.setPadding(0, 24, 0, 24);
        return s;
    }
}
