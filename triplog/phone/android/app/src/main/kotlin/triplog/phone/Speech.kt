// Speech.kt: one spoken answer at a time, through Android's SpeechRecognizer (on the phone itself when the device has an
// offline model, asked for with EXTRA_PREFER_OFFLINE). listen() starts the microphone; onBegin says the driver
// started talking (so a silence timer can stop); onText gets what was heard, or null when nothing was understood.
// Turning speech into values is in the Go side (voice.go), which is tested.
//
// One recognizer is kept for the whole walk and reused for every field: creating and destroying one per field made
// the Google recognizer service drop the connection ("speech error 11", server disconnected) within seconds. A
// listen starts a moment after the previous one was cancelled, and a connection error recreates the recognizer and
// tries again (twice) before it is reported as a failure through onFail.
package triplog.phone

import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.speech.RecognitionListener
import android.speech.RecognizerIntent
import android.speech.SpeechRecognizer

class Speech(private val ctx: Context, private val onBegin: () -> Unit, private val onText: (String?) -> Unit, private val onFail: (Int) -> Unit) {
    private val ui = Handler(Looper.getMainLooper())
    private var rec: SpeechRecognizer? = null
    private var gen = 0            // a start scheduled for an older listen is dropped
    private var listening = false  // callbacks are acted on only while a listen is in progress
    private var tries = 0          // reconnects used for the current listen
    private var bias: List<String> = emptyList()

    val available get() = SpeechRecognizer.isRecognitionAvailable(ctx)

    private val listener = object : RecognitionListener {
        override fun onBeginningOfSpeech() { if (listening) onBegin() }
        override fun onResults(b: Bundle?) {
            if (!listening) return
            listening = false
            onText(b?.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION)?.firstOrNull())
        }
        override fun onError(error: Int) {
            if (!listening) return
            listening = false
            when (error) {
                // 6 (no speech) and 7 (no match) are just silence.
                SpeechRecognizer.ERROR_SPEECH_TIMEOUT, SpeechRecognizer.ERROR_NO_MATCH -> onText(null)
                // Connection trouble (11 server disconnected, 5 client, 8 busy, 10 too many requests): start over with a
                // fresh recognizer, twice, before telling the driver.
                SpeechRecognizer.ERROR_SERVER_DISCONNECTED, SpeechRecognizer.ERROR_CLIENT, SpeechRecognizer.ERROR_RECOGNIZER_BUSY,
                SpeechRecognizer.ERROR_TOO_MANY_REQUESTS -> if (tries < 2) { tries++; release(); start(450) } else onFail(error)
                else -> onFail(error)
            }
        }
        override fun onReadyForSpeech(p: Bundle?) { tries = 0 }
        override fun onRmsChanged(v: Float) {}
        override fun onBufferReceived(b: ByteArray?) {}
        override fun onEndOfSpeech() {}
        override fun onPartialResults(b: Bundle?) {}
        override fun onEvent(t: Int, b: Bundle?) {}
    }

    private fun ensure(): SpeechRecognizer = rec ?: SpeechRecognizer.createSpeechRecognizer(ctx).also { it.setRecognitionListener(listener); rec = it }

    private fun release() {
        rec?.let { it.setRecognitionListener(null); it.cancel(); it.destroy() }
        rec = null
    }

    private fun start(delayMs: Long) {
        val mine = ++gen
        ui.postDelayed({
            if (mine != gen) return@postDelayed
            val i = Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH)
                .putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
                .putExtra(RecognizerIntent.EXTRA_PREFER_OFFLINE, true)
                .putExtra(RecognizerIntent.EXTRA_MAX_RESULTS, 1)
            if (bias.isNotEmpty() && Build.VERSION.SDK_INT >= 33) i.putStringArrayListExtra(RecognizerIntent.EXTRA_BIASING_STRINGS, ArrayList(bias))
            listening = true
            ensure().startListening(i)
        }, delayMs)
    }

    /** Listens for one answer; the answer arrives through onText (null: silence) or onFail. */
    fun listen(bias: List<String>) {
        this.bias = bias; tries = 0
        listening = false
        rec?.cancel()
        start(250) // let the service finish the cancelled listen before the next one
    }

    /** Stops the current listen (nothing is reported) but keeps the recognizer for the next field. */
    fun stop() {
        gen++; listening = false
        rec?.cancel()
    }

    /** Ends the walk: frees the recognizer and the microphone. */
    fun close() { stop(); release() }
}
