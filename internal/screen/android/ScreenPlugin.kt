package dev.mygo

import android.app.Activity
import android.content.Context
import android.media.AudioManager
import android.provider.Settings
import android.view.WindowManager
import org.json.JSONObject

/**
 * The screen's brightness and the media's volume, which a player's side
 * gestures move: the left of the video drags the brightness, the right the
 * volume, as a phone's own player has it.
 *
 * Brightness rides the window: setting it overrides the system's own until
 * something sets it back, which restoreBrightness does -- a player that
 * leaves without handing it back leaves the screen dark for the whole phone.
 */
class ScreenPlugin : MyGoPlugin {
    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        val a: Activity = PluginHost.activity ?: run {
            reply.failure(PluginFailure("NoActivity", "the app's window is closed"))
            return
        }
        when (method) {
            "brightness" -> {
                val w = a.window
                val v = args.optDouble("value", -1.0)
                if (v < 0) {
                    // The window's own, when a player has one on it; the
                    // system's setting otherwise, as 0..255 read as 0..1.
                    val cur = w.attributes.screenBrightness
                    val r = JSONObject()
                    if (cur >= 0f) {
                        r.put("value", cur.toDouble())
                        r.put("system", false)
                    } else {
                        val sys = Settings.System.getInt(
                            a.contentResolver, Settings.System.SCREEN_BRIGHTNESS, 128)
                        r.put("value", sys / 255.0)
                        r.put("system", true)
                    }
                    reply.success(r)
                } else {
                    // 0 is the darkest the window can ask for: a drag to the
                    // end of the side reaches it and the screen goes as dim as
                    // the panel allows, not a stop 1% above it.
                    val lp = w.attributes
                    lp.screenBrightness = v.toFloat().coerceIn(0f, 1.0f)
                    w.attributes = lp
                    reply.success(null)
                }
            }
            "restoreBrightness" -> {
                val lp = a.window.attributes
                lp.screenBrightness = WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_NONE
                a.window.attributes = lp
                reply.success(null)
            }
            "volume" -> {
                val av = a.getSystemService(Context.AUDIO_SERVICE) as AudioManager
                val v = args.optDouble("value", -1.0)
                if (v < 0) {
                    val r = JSONObject()
                    r.put("value", av.getStreamVolume(AudioManager.STREAM_MUSIC))
                    r.put("max", av.getStreamMaxVolume(AudioManager.STREAM_MUSIC))
                    reply.success(r)
                } else {
                    av.setStreamVolume(
                        AudioManager.STREAM_MUSIC,
                        v.toInt().coerceIn(0, av.getStreamMaxVolume(AudioManager.STREAM_MUSIC)),
                        0)
                    reply.success(null)
                }
            }
            else -> reply.failure(PluginFailure("NoMethod", "screen has no $method"))
        }
    }
}
