package douyin.internal.speech

import android.content.Context
import android.speech.tts.TextToSpeech
import android.speech.tts.UtteranceProgressListener
import android.os.Handler
import android.os.Looper
import dev.mygo.Native
import java.util.Locale

// The implementation of package speech on Android: the system's
// TextToSpeech engine, reading a chapter's text aloud (智能朗读).
//
// The engine is built on a thread of its own and the call returns at once.
// On the phones this module runs on, the main thread is the one the UI
// draws on: a phone with no voice engine leaves TextToSpeech's constructor
// waiting on a service that never answers, and the screen would freeze
// behind it — silent, with nothing said about why. The watchdog below
// reports that silence instead of hanging on it.

fun makeSpeaker(): Speaker = AndroidSpeaker()

private const val NO_ENGINE = "这台设备没有语音引擎：装好系统的文字转语音服务后即可朗读"
private const val INIT_MS = 8000L

private class AndroidSpeaker : Speaker {
    private val lock = Any()
    private val main = Handler(Looper.getMainLooper())
    private var tts: TextToSpeech? = null
    private var starting = false
    private var ready = false
    private var failed = false
    private var tuned = false
    // What waits for the engine to come up, and what the speech in
    // progress reports to.
    private val queued = mutableListOf<() -> Unit>()
    private var current: ((Boolean, String) -> Unit)? = null

    private val watchdog = Runnable { fail(NO_ENGINE) }

    // startEngine builds the engine off the main thread; call under lock.
    private fun startEngine() {
        if (starting || ready || failed) return
        starting = true
        val ctx: Context = Native.context
        main.postDelayed(watchdog, INIT_MS)
        Thread({
            val built = try {
                TextToSpeech(ctx) { status -> onInit(status) }
            } catch (e: Throwable) {
                null
            }
            if (built == null) {
                fail("语音引擎初始化失败")
            } else {
                synchronized(lock) {
                    if (tts == null) tts = built
                }
                main.post { settle() }
            }
        }, "mygo-speech-engine").start()
    }

    private fun onInit(status: Int) {
        main.removeCallbacks(watchdog)
        if (status != TextToSpeech.SUCCESS) {
            fail("语音引擎初始化失败")
            return
        }
        synchronized(lock) { ready = true }
        settle()
    }

    // settle tunes the engine and runs what waited for it, once it is both
    // built and ready.
    private fun settle() {
        val t: TextToSpeech
        val run: List<() -> Unit>
        var tune = false
        synchronized(lock) {
            if (failed || !ready) return
            val engine = tts ?: return
            t = engine
            if (!tuned) {
                tuned = true
                tune = true
            }
            run = queued.toList()
            queued.clear()
        }
        if (tune) tuneUp(t)
        run.forEach { it() }
    }

    private fun tuneUp(t: TextToSpeech) {
        t.language = Locale.SIMPLIFIED_CHINESE
        t.setOnUtteranceProgressListener(object : UtteranceProgressListener() {
            override fun onStart(utteranceId: String?) {}

            override fun onDone(utteranceId: String?) {
                if (utteranceId != LAST) return
                val done = synchronized(lock) { current }
                if (done != null) {
                    synchronized(lock) { current = null }
                    done(false, "")
                }
            }

            @Deprecated("Deprecated in Java")
            override fun onError(utteranceId: String?) {
                onError(utteranceId, -1)
            }

            override fun onError(utteranceId: String?, errorCode: Int) {
                val done = synchronized(lock) { current }
                if (done != null) {
                    synchronized(lock) { current = null }
                    done(true, "朗读出错 ($errorCode)")
                }
            }
        })
    }

    private fun fail(message: String) {
        main.removeCallbacks(watchdog)
        val done: ((Boolean, String) -> Unit)?
        synchronized(lock) {
            if (failed) return
            failed = true
            queued.clear()
            done = current
            current = null
        }
        done?.invoke(true, message)
    }

    override fun speak(text: String, rate: Double, done: (Boolean, String) -> Unit) {
        var refuse = false
        var go = false
        var run: (() -> Unit)? = null
        synchronized(lock) {
            if (failed) {
                refuse = true
            } else {
                current = done
                val chunks = chunk(text)
                val action = {
                    val t = tts
                    if (t == null || !ready) {
                        current = null
                        done(true, NO_ENGINE)
                    } else {
                        t.setSpeechRate(rate.toFloat())
                        if (chunks.isEmpty()) {
                            current = null
                            done(false, "")
                        } else {
                            for ((i, c) in chunks.withIndex()) {
                                val id = if (i == chunks.size - 1) LAST else i.toString()
                                if (t.speak(c, TextToSpeech.QUEUE_ADD, null, id) != TextToSpeech.SUCCESS) {
                                    current = null
                                    done(true, "朗读没能开始")
                                    break
                                }
                            }
                        }
                    }
                }
                run = action
                if (ready) go = true else queued.add(action)
            }
        }
        when {
            refuse -> done(true, NO_ENGINE)
            go -> run?.invoke()
            else -> synchronized(lock) { startEngine() }
        }
    }

    override fun stop() {
        synchronized(lock) {
            current = null
            queued.clear()
            if (ready) tts?.stop()
        }
    }

    companion object {
        private const val LAST = "last"
    }
}

/** Android caps an utterance at 4000 chars: split on line and sentence ends. */
private fun chunk(text: String): List<String> {
    val max = 3800
    if (text.length <= max) {
        return if (text.isBlank()) emptyList() else listOf(text)
    }
    val out = mutableListOf<String>()
    var start = 0
    while (start < text.length) {
        var end = minOf(start + max, text.length)
        if (end < text.length) {
            // Back up to the last line or sentence break the chunk keeps.
            val window = text.substring(start, end)
            val cut = maxOf(window.lastIndexOf('\n'), window.lastIndexOf('。'), window.lastIndexOf('！'), window.lastIndexOf('？'))
            if (cut > max / 2) end = start + cut + 1
        }
        val piece = text.substring(start, end).trim()
        if (piece.isNotEmpty()) out.add(piece)
        start = end
    }
    return out
}
