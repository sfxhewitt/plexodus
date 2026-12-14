package app.plexodus

import android.app.Activity
import android.app.UiModeManager
import android.content.pm.PackageManager
import android.content.res.Configuration
import android.content.ActivityNotFoundException
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.util.Log
import android.view.KeyEvent
import android.view.View
import android.webkit.ConsoleMessage
import android.webkit.CookieManager
import android.webkit.JavascriptInterface
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.TextView
import org.json.JSONObject

/**
 * The Plexodus web UI in a WebView. The page talks to us through the
 * `PlexodusNative` object (see web/src/native.ts) to start the native player.
 */
class MainActivity : Activity() {
    private lateinit var web: WebView
    private lateinit var errorView: View
    private lateinit var server: String
    private val updater by lazy { Updater(this) }

    /**
     * Android closed the app behind the user's back (out of memory, or a long
     * spell in the background) and has now rebuilt this screen: the page goes
     * back where it was and doesn't ask "Who's watching?" again.
     */
    private var restored = false

    /** Fire TV, Android TV, Shield: the page shows its 10-foot interface. */
    private val isTv: Boolean by lazy {
        val ui = getSystemService(UI_MODE_SERVICE) as UiModeManager
        ui.currentModeType == Configuration.UI_MODE_TYPE_TELEVISION ||
            packageManager.hasSystemFeature(PackageManager.FEATURE_LEANBACK) ||
            packageManager.hasSystemFeature("amazon.hardware.fire_tv")
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        Prefs.migrateDisplayLag(this, PlayerActivity.lagForRate(60f))
        val saved = Prefs.server(this)
        if (saved == null) {
            startActivity(Intent(this, ConnectActivity::class.java))
            finish()
            return
        }
        server = saved
        setContentView(R.layout.activity_main)
        web = findViewById(R.id.web)
        errorView = findViewById(R.id.error)
        web.setBackgroundColor(BG)

        with(web.settings) {
            javaScriptEnabled = true
            domStorageEnabled = true
            mediaPlaybackRequiresUserGesture = false
            useWideViewPort = true
            loadWithOverviewMode = true
            cacheMode = WebSettings.LOAD_DEFAULT
            userAgentString = "$userAgentString Plexodus/${BuildConfig.VERSION_NAME} Android${if (isTv) " TV" else ""}"
            // The TV interface sizes itself to the screen; the system font
            // scale (often raised on TVs) would otherwise blow every word up.
            if (isTv) textZoom = 100
        }
        if (isTv) {
            web.isVerticalScrollBarEnabled = false
            web.isHorizontalScrollBarEnabled = false
            web.overScrollMode = View.OVER_SCROLL_NEVER
            web.requestFocus()
        }
        CookieManager.getInstance().setAcceptCookie(true)
        CookieManager.getInstance().setAcceptThirdPartyCookies(web, true)
        web.addJavascriptInterface(Bridge(), "PlexodusNative")

        web.webViewClient = object : WebViewClient() {
            override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
                val u = request.url
                // Embedded frames (trailers behind the TV art) navigate on their
                // own; never hand those to another app.
                if (!request.isForMainFrame) return false
                if ((u.scheme == "http" || u.scheme == "https") && sameServer(u)) return false
                // vlc://, mailto:, other sites: hand to the system.
                try {
                    startActivity(Intent(Intent.ACTION_VIEW, u))
                } catch (_: ActivityNotFoundException) {
                }
                return true
            }

            override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
                if (request.isForMainFrame) showError(error.description?.toString() ?: getString(R.string.error_unreachable))
            }

            override fun onReceivedHttpError(view: WebView, request: WebResourceRequest, errorResponse: WebResourceResponse) {
                if (request.isForMainFrame && errorResponse.statusCode >= 500) {
                    showError(getString(R.string.error_server, errorResponse.statusCode))
                }
            }

            override fun onPageFinished(view: WebView, url: String) {
                CookieManager.getInstance().flush()
            }
        }
        web.webChromeClient = object : WebChromeClient() {
            override fun onConsoleMessage(m: ConsoleMessage): Boolean {
                Log.d("PlexodusWeb", "${m.message()} (${m.sourceId()}:${m.lineNumber()})")
                return true
            }
        }

        findViewById<View>(R.id.retry).setOnClickListener {
            errorView.visibility = View.GONE
            web.loadUrl(server)
        }
        findViewById<View>(R.id.change_server).setOnClickListener { changeServer() }

        // An invite code opens its sign-up page first.
        val start = intent.getStringExtra(EXTRA_START_PATH)?.let { server.trimEnd('/') + it } ?: server
        restored = savedInstanceState != null && web.restoreState(savedInstanceState) != null
        if (!restored) web.loadUrl(start)
        Updater.cleanup(this)
    }

    /** Opened again for a page (plexodus://play): load it in place of whatever is showing. */
    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        val path = intent.getStringExtra(EXTRA_START_PATH) ?: return
        if (!::web.isInitialized) return
        errorView.visibility = View.GONE
        web.loadUrl(server.trimEnd('/') + path)
    }

    private fun sameServer(u: Uri): Boolean {
        val s = Uri.parse(server)
        return u.host.equals(s.host, ignoreCase = true) && u.port == s.port
    }

    private fun showError(message: String) {
        findViewById<TextView>(R.id.error_text).text = message
        errorView.visibility = View.VISIBLE
    }

    private fun changeServer() {
        startActivity(Intent(this, ConnectActivity::class.java).putExtra(ConnectActivity.EXTRA_CHANGE, true))
        finish()
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        if (::web.isInitialized) web.saveState(outState)
    }

    override fun onKeyDown(keyCode: Int, event: KeyEvent): Boolean {
        if (keyCode == KeyEvent.KEYCODE_BACK && isTv && ::web.isInitialized && errorView.visibility != View.VISIBLE) {
            if (event.repeatCount > 0) return true
            // The TV page decides: close a dialog, go back a page, or leave the app.
            web.evaluateJavascript(
                "(function(){try{return window.__plexodusBack?window.__plexodusBack():'none'}catch(e){return 'none'}})()",
            ) { result ->
                when (result?.trim('"')) {
                    "handled" -> {}
                    "exit" -> finish()
                    else -> if (web.canGoBack()) web.goBack() else finish()
                }
            }
            return true
        }
        if (keyCode == KeyEvent.KEYCODE_BACK && ::web.isInitialized && errorView.visibility != View.VISIBLE && web.canGoBack()) {
            web.goBack()
            return true
        }
        return super.onKeyDown(keyCode, event)
    }

    override fun onResume() {
        super.onResume()
        if (::web.isInitialized) {
            web.onResume()
            updater.autoCheck()
        }
    }

    override fun onPause() {
        if (::web.isInitialized) web.onPause()
        CookieManager.getInstance().flush()
        super.onPause()
    }

    override fun onDestroy() {
        if (::web.isInitialized) {
            updater.dismiss()
            web.destroy()
        }
        super.onDestroy()
    }

    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode == REQ_CALIBRATE) {
            // Let TV Settings show the new value.
            web.evaluateJavascript(
                "window.dispatchEvent(new CustomEvent('plexodus:audio-delay',{detail:${Prefs.audioDelay(this)}}))", null,
            )
            return
        }
        if (requestCode != REQ_PLAY) return
        // Tell the page how playback went so it can resume, show "up next", etc.
        val detail = try {
            JSONObject(data?.getStringExtra(PlayerActivity.EXTRA_RESULT) ?: "{}")
        } catch (_: Exception) {
            JSONObject()
        }
        detail.put("seq", System.currentTimeMillis())
        Log.i("Plexodus", "player result to the page: ${detail.optLong("lastItemId")} at ${detail.optDouble("position")} of ${detail.optDouble("duration")}")
        tellPlayerClosed(detail.toString())
    }

    /**
     * Hands the player's result to the page. This arrives before the WebView
     * is resumed, and after a long film the page didn't always get it (three
     * films watched to the end kept "Mark watched" on their page, Cube, Nov
     * 2026), so it is said again once the page is back on screen; the page
     * only acts on the first copy it sees.
     */
    private fun tellPlayerClosed(detail: String) {
        val js = "(function(d){if(window.__plexodusEnded===d.seq)return;window.__plexodusEnded=d.seq;" +
            "window.dispatchEvent(new CustomEvent('plexodus:native-ended',{detail:d}))})($detail)"
        web.evaluateJavascript(js, null)
        for (after in longArrayOf(400, 1500, 4000)) {
            web.postDelayed({ if (!isFinishing && !isDestroyed) web.evaluateJavascript(js, null) }, after)
        }
    }

    /** Methods the web UI can call. Each runs on a WebView thread, so hop to the UI thread. */
    inner class Bridge {
        @JavascriptInterface
        fun play(json: String) {
            val req = try {
                JSONObject(json)
            } catch (e: Exception) {
                Log.w("Plexodus", "bad play request: $json")
                return
            }
            runOnUiThread {
                val cookie = CookieManager.getInstance().getCookie(server) ?: ""
                startActivityForResult(PlayerActivity.intent(this@MainActivity, server, cookie, req), REQ_PLAY)
            }
        }

        @JavascriptInterface
        fun changeServer() {
            runOnUiThread { this@MainActivity.changeServer() }
        }

        @JavascriptInterface
        fun version(): String = BuildConfig.VERSION_NAME

        @JavascriptInterface
        fun platform(): String = "android"

        /** This shell keeps embedded frames (YouTube trailers) inside the page. */
        @JavascriptInterface
        fun canEmbed(): Boolean = true

        /** Player features the web UI can rely on (older apps lack this). */
        @JavascriptInterface
        fun features(): String = if (BuildConfig.SELF_UPDATE) "recap,avsync,avsync-phone,engine,framerate-option,update" else "recap,avsync,avsync-phone,engine,framerate-option"

        /** The TV player's engine on this device: "exo" (as Plex) or "vlc". */
        @JavascriptInterface
        fun playerEngine(): String = Prefs.engine(this@MainActivity)

        @JavascriptInterface
        fun setPlayerEngine(engine: String) {
            Prefs.setEngine(this@MainActivity, engine)
        }

        /** Whether the player switches the TV to the film's frame rate (off by default). */
        @JavascriptInterface
        fun matchFrameRate(): Boolean = Prefs.matchFrameRate(this@MainActivity)

        @JavascriptInterface
        fun setMatchFrameRate(on: Boolean) {
            Prefs.setMatchFrameRate(this@MainActivity, on)
        }

        /** "Check for updates" in Settings: the app shows its own dialogs. */
        @JavascriptInterface
        fun checkForUpdates() {
            runOnUiThread { updater.manualCheck() }
        }

        /** This device's lip sync offset in ms (positive = sound later). */
        @JavascriptInterface
        fun audioDelay(): Int = Prefs.audioDelay(this@MainActivity)

        @JavascriptInterface
        fun setAudioDelay(ms: Int) {
            Prefs.setAudioDelay(this@MainActivity, ms)
        }

        /** Opens the flash-and-beep calibration in the real player. */
        @JavascriptInterface
        fun calibrateAudio() {
            runOnUiThread {
                startActivityForResult(PlayerActivity.calibrationIntent(this@MainActivity, server), REQ_CALIBRATE)
            }
        }

        /** Lip sync with a phone: the player shows a QR code, the phone films the TV, the fix applies itself. */
        @JavascriptInterface
        fun calibrateWithPhone() {
            runOnUiThread {
                val cookie = CookieManager.getInstance().getCookie(server) ?: ""
                startActivityForResult(PlayerActivity.calibrationIntent(this@MainActivity, server, cookie, phone = true), REQ_CALIBRATE)
            }
        }

        /** True when this screen was rebuilt after Android closed the app, not opened by the user. */
        @JavascriptInterface
        fun restored(): Boolean = this@MainActivity.restored

        @JavascriptInterface
        fun isTv(): Boolean = this@MainActivity.isTv

        @JavascriptInterface
        fun exit() {
            runOnUiThread { finish() }
        }
    }

    companion object {
        /**
         * The HDR formats the TV is being sent ("dv,hdr10,hlg"), empty when the
         * picture going out is plain SDR. The player keeps off Dolby Vision
         * when the TV isn't being sent it (see ExoEngine).
         */
        fun hdrTypes(context: android.content.Context): String {
            // Fire TV says outright when the output is SDR (the TV, its HDMI
            // input or the box's own setting): sys.display-hdr is "none".
            val fire = try {
                Class.forName("android.os.SystemProperties").getMethod("get", String::class.java)
                    .invoke(null, "sys.display-hdr") as? String
            } catch (_: Throwable) {
                null
            }
            if (fire.equals("none", ignoreCase = true)) return ""
            // With HDR on it lists what goes out, e.g. "DolbyVision_HLG_HDR10_".
            if (!fire.isNullOrBlank()) {
                val f = fire.lowercase()
                return listOfNotNull(
                    "dv".takeIf { "dolbyvision" in f }, "hdr10".takeIf { "hdr10" in f }, "hlg".takeIf { "hlg" in f },
                ).joinToString(",")
            }
            val display = (context.getSystemService(android.content.Context.DISPLAY_SERVICE) as android.hardware.display.DisplayManager)
                .getDisplay(android.view.Display.DEFAULT_DISPLAY)
            @Suppress("DEPRECATION")
            val types = display?.hdrCapabilities?.supportedHdrTypes ?: IntArray(0)
            return types.toList().mapNotNull {
                when (it) {
                    android.view.Display.HdrCapabilities.HDR_TYPE_DOLBY_VISION -> "dv"
                    android.view.Display.HdrCapabilities.HDR_TYPE_HDR10 -> "hdr10"
                    android.view.Display.HdrCapabilities.HDR_TYPE_HLG -> "hlg"
                    android.view.Display.HdrCapabilities.HDR_TYPE_HDR10_PLUS -> "hdr10+"
                    else -> null
                }
            }.joinToString(",")
        }

        const val EXTRA_START_PATH = "startPath"
        private const val REQ_PLAY = 1
        private const val REQ_CALIBRATE = 2
        const val BG = 0xFF050505.toInt()
    }
}
