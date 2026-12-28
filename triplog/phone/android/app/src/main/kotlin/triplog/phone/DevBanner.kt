// DevBanner.kt: the "DEV" line at the top of the screens of the dev build (applicationId triplog.phone.dev), so it cannot be
// mistaken for the real app. Null in the real build.
package triplog.phone

import android.content.Context
import android.graphics.Color
import android.graphics.Typeface
import android.widget.TextView

fun devBanner(ctx: Context): TextView? = if (!BuildConfig.DEV) null else TextView(ctx).apply {
    text = "DEV build: separate data, not the real trip log"
    textSize = 14f; setTypeface(typeface, Typeface.BOLD); setTextColor(Color.WHITE); setBackgroundColor(Color.parseColor("#B71C1C"))
    setPadding(16, 6, 16, 6)
}
