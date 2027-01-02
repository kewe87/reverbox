package app.techo5.panel;

import android.content.Context;
import android.system.ErrnoException;
import android.system.Os;
import android.system.OsConstants;
import android.util.Log;

import java.io.File;

/**
 * The directory echod is started in, with it as HOME. echod takes it as its own only when the path
 * ends in /app.techo5.panel/files (techo5's layout/device_panel.go). Under another package id
 * (PANEL_APP_ID in tools/build-apk.sh) it does not, so there the path is a link of that name back to
 * the app's files directory: the same files, under the name echod looks for.
 */
final class DaemonHome {
    private static final String NAME = "app.techo5.panel";

    private DaemonHome() {
    }

    static File of(Context ctx) {
        File files = ctx.getFilesDir();
        if (files.getAbsolutePath().endsWith("/" + NAME + "/files")) return files;
        File parent = new File(files, NAME);
        File link = new File(parent, "files");
        if (!parent.isDirectory() && !parent.mkdirs()) Log.w("techo5-panel", "could not make " + parent);
        try {
            Os.symlink(files.getAbsolutePath(), link.getAbsolutePath());
        } catch (ErrnoException e) {
            if (e.errno != OsConstants.EEXIST) Log.w("techo5-panel", "linking echod's directory: " + e.getMessage());
        }
        return link;
    }
}
