package douyin.internal.speech

import android.content.Context
import android.speech.tts.TextToSpeech
import android.speech.tts.UtteranceProgressListener
import dev.mygo.Native
import java.util.Locale

// The implementation of package speech on Android: the system's
// TextToSpeech engine, reading a chapter's text aloud (智能朗读). The
// engine comes up on the first Speak; everything the user queues before
// it is ready runs then, in order.

fun makeSpeaker(): Speaker = AndroidSpeaker()

private class AndroidSpeaker : Speaker {
    private val lock = Any()
    private var tts: TextToSpeech? = null
    private var ready = false
    private var failed = false
    // What waits for the engine to come up, and what the speech in
    // progress reports to.
    private var queued: MutableList<() -> Unit>? = null
    private var current: ((Boolean, String) -> Unit)? = null

    private fun engine(): TextToSpeech? {
        synchronized(lock) {
            tts?.let { return if (ready) it else null }
            if (failed) return null
            val ctx: Context = Native.context
            queued = mutableListOf()
            tts = TextToSpeech(ctx) { status -> onInit(status) }
            return null
        }
    }

    private fun onInit(status: Int) {
        synchronized(lock) {
            val t = tts ?: return
            if (status == TextToSpeech.SUCCESS) {
                ready = true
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
                queued?.forEach { it() }
            } else {
                failed = true
                val done = current
                current = null
                done?.invoke(true, "语音引擎初始化失败")
            }
            queued = null
        }
    }

    override fun speak(text: String, rate: Double, done: (Boolean, String) -> Unit) {
        synchronized(lock) {
            if (failed) {
                done(true, "语音引擎不可用")
                return
            }
            current = done
            val chunks = chunk(text)
            val run = {
                val t = tts
                if (t != null) {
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
            if (ready) run() else queued?.add(run)
        }
    }

    override fun stop() {
        synchronized(lock) {
            current = null
            queued?.clear()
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
