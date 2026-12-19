package app.plexodus

import android.content.Context
import android.media.MediaMetadata
import android.media.session.MediaSession
import android.media.session.PlaybackState
import android.os.SystemClock

/**
 * Tells Android what the player is showing: a media session with the title, the episode, the length,
 * where it's up to and whether it's playing. Without one the TV only knows "Plexodus is open". Danny's
 * TV dashboard reads it (LUMEN Home's TV report, 19 Dec 2026: "it needs to be live"), as does anything
 * else that lists what a TV is playing. Play, pause and seek sent to the session (Alexa, Google
 * Assistant, headphone buttons) come back through [Controls]; the remote's own keys still go to the
 * player first, as before.
 */
class NowPlaying(context: Context, private val controls: Controls) {
    interface Controls {
        fun play()
        fun pause()
        fun seekTo(ms: Long)
    }

    private val session = MediaSession(context, "Plexodus").apply {
        setCallback(object : MediaSession.Callback() {
            override fun onPlay() = controls.play()
            override fun onPause() = controls.pause()
            override fun onSeekTo(pos: Long) = controls.seekTo(pos)
        })
        isActive = true
    }
    private var shown: List<Any>? = null
    private var released = false

    /** What's on screen: e.g. the show and "S1 · E3 · Title", or a film and its year. */
    fun show(title: String, subtitle: String, durationMs: Long) {
        val key = listOf(title, subtitle, durationMs)
        if (released || key == shown) return
        shown = key
        session.setMetadata(
            MediaMetadata.Builder()
                .putString(MediaMetadata.METADATA_KEY_TITLE, title)
                .putString(MediaMetadata.METADATA_KEY_DISPLAY_TITLE, title)
                .putString(MediaMetadata.METADATA_KEY_DISPLAY_SUBTITLE, subtitle)
                .putLong(MediaMetadata.METADATA_KEY_DURATION, durationMs.coerceAtLeast(0L))
                .build(),
        )
    }

    /** Playing, paused or loading, and where it's up to now. */
    fun state(playing: Boolean, loading: Boolean, positionMs: Long) {
        if (released) return
        val state = when {
            loading -> PlaybackState.STATE_BUFFERING
            playing -> PlaybackState.STATE_PLAYING
            else -> PlaybackState.STATE_PAUSED
        }
        session.setPlaybackState(
            PlaybackState.Builder()
                .setActions(PlaybackState.ACTION_PLAY or PlaybackState.ACTION_PAUSE or PlaybackState.ACTION_PLAY_PAUSE or PlaybackState.ACTION_SEEK_TO)
                .setState(state, positionMs.coerceAtLeast(0L), if (state == PlaybackState.STATE_PLAYING) 1f else 0f, SystemClock.elapsedRealtime())
                .build(),
        )
    }

    fun release() {
        if (released) return
        released = true
        session.isActive = false
        session.release()
    }
}
