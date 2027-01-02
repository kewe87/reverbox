package app.techo5.panel;

import android.app.Activity;
import android.content.Context;
import android.content.Intent;
import android.os.Bundle;
import android.os.Process;

/**
 * Restarts the app. It runs in a process of its own (the manifest), ends the app's process, which takes
 * echod with it, and starts the panel again.
 */
public class RestartActivity extends Activity {
    private static final String PID = "pid";

    static void restart(Context ctx) {
        ctx.startActivity(new Intent(ctx, RestartActivity.class)
                .putExtra(PID, Process.myPid())
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
    }

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        int pid = getIntent().getIntExtra(PID, 0);
        if (pid > 0) Process.killProcess(pid);
        startActivity(new Intent(this, MainActivity.class)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK));
        finish();
        Runtime.getRuntime().exit(0);
    }
}
