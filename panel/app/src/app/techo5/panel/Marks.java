package app.techo5.panel;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.view.View;

/**
 * The privacy marks echod draws over its own screens, over the start page: the camera sent to somebody
 * (green, rightmost) and the room's sound sent or listened to (amber), HomeState.CAMERA and ROOM.
 * It takes no touches.
 */
final class Marks extends View {
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final float dp;
    private int which;

    Marks(Context context) {
        super(context);
        dp = context.getResources().getDisplayMetrics().density;
        setVisibility(GONE);
    }

    void show(int marks) {
        if (marks == which) return;
        which = marks;
        setContentDescription(marks == HomeState.CAMERA ? "Camera in use"
                : marks == HomeState.ROOM ? "Microphone in use" : "Camera and microphone in use");
        setVisibility(marks == 0 ? GONE : VISIBLE);
        invalidate();
    }

    @Override
    protected void onMeasure(int widthSpec, int heightSpec) {
        setMeasuredDimension(Math.round(52 * dp), Math.round(30 * dp));
    }

    @Override
    protected void onDraw(Canvas canvas) {
        float x = getWidth() - 16 * dp;
        if ((which & HomeState.CAMERA) != 0) {
            dot(canvas, x, 0xff3ccb7f);
            x -= 20 * dp;
        }
        if ((which & HomeState.ROOM) != 0) dot(canvas, x, 0xffe08a10);
    }

    private void dot(Canvas canvas, float x, int color) {
        float y = getHeight() / 2f;
        paint.setColor(0xa0000000);
        canvas.drawCircle(x, y, 10 * dp, paint);
        paint.setColor(color);
        canvas.drawCircle(x, y, 6 * dp, paint);
    }
}
