package app.plexodus

import android.content.Context
import android.util.Log
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.concurrent.Executors

/**
 * What the player did, kept on the device: when it buffered, reopened the
 * stream, was paused from outside, ended. The TV's own log only reaches back
 * a couple of minutes, so a stutter reported after the fact left no trace.
 * Read with `adb shell cat /sdcard/Android/data/app.plexodus/files/player.log`
 * (player.old.log is the part before it).
 */
object PlayerLog {
    private const val TAG = "PlexodusPlayer"
    private const val MAX_BYTES = 256 * 1024
    private val writer = Executors.newSingleThreadExecutor()
    private val stamp = SimpleDateFormat("MM-dd HH:mm:ss.SSS", Locale.US)

    @Volatile
    private var file: File? = null

    fun init(ctx: Context) {
        if (file != null) return
        file = try {
            ctx.applicationContext.getExternalFilesDir(null)?.let { File(it, "player.log") }
        } catch (_: Exception) {
            null
        }
    }

    fun add(line: String) {
        Log.i(TAG, line)
        val f = file ?: return
        val at = Date()
        writer.execute {
            try {
                if (f.length() > MAX_BYTES) {
                    val old = File(f.parentFile, "player.old.log")
                    old.delete()
                    f.renameTo(old)
                }
                f.appendText("${stamp.format(at)} $line\n")
            } catch (_: Exception) {
                // Storage full or unavailable: the log is a convenience.
            }
        }
    }
}
