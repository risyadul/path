package com.risyadul.path.replay.internal.capture

import android.content.Context
import android.graphics.drawable.ColorDrawable
import android.os.Bundle
import android.os.SystemClock
import android.view.View
import android.view.ViewGroup
import android.webkit.WebView
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.risyadul.path.replay.R
import com.risyadul.path.replay.internal.config.MaskingRules
import org.json.JSONArray
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import com.risyadul.path.autocapture.R as AutocaptureR

/**
 * Measures the main-thread part of one replay capture (the mask walk) on a real device: a
 * 1080×2400 px screen of 40 list rows, each a card with an image, two labels, a button and a
 * nested layout (about 1,000 views), with 20 remote masking rules. The release gate is p95 ≤ 4 ms
 * (docs/PLAN.md §3.2). Results go to instrumentation status and Logcat.
 */
@RunWith(AndroidJUnit4::class)
class CaptureTimingTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context: Context = instrumentation.targetContext
    private val tags = MaskTags(AutocaptureR.id.path_mask, R.id.path_unmask)

    @Test
    fun maskWalkStaysWithinTheCaptureBudget() {
        val samples = LongArray(SAMPLES)
        var views = 0
        var masks = 0
        instrumentation.runOnMainSync {
            val root = heavyTree()
            val collector = MaskCollector(tags)
            val rules = rules()
            val rects = MaskRects()
            repeat(
                WARMUP,
            ) { collector.collect(root, rules, Long.MAX_VALUE / 2, rects, AutocaptureR.id.path_element_id) }
            for (i in 0 until SAMPLES) {
                val start = SystemClock.elapsedRealtimeNanos()
                collector.collect(root, rules, start + DEADLINE_NANOS, rects, AutocaptureR.id.path_element_id)
                samples[i] = SystemClock.elapsedRealtimeNanos() - start
            }
            views = rects.visited
            masks = rects.count
        }
        samples.sort()
        val report = "mask walk views=$views masks=$masks p50=${samples.p(
            50,
        )} p95=${samples.p(95)} max=${samples.last()} ns"
        android.util.Log.i(TAG, report)
        instrumentation.sendStatus(0, Bundle().apply { putString("path.replayCaptureTiming", report) })
        assertTrue(report, samples.p(95) <= MAX_P95_NANOS)
    }

    @Test
    fun webViewsAreMaskedOnDevice() {
        instrumentation.runOnMainSync {
            val root = FrameLayout(context)
            root.addView(WebView(context), FrameLayout.LayoutParams(400, 300))
            layout(root)
            val rects = MaskRects()
            MaskCollector(tags).collect(root, MaskingRules.EMPTY, Long.MAX_VALUE / 2, rects)
            assertEquals(listOf(0, 0, 400, 300), rects.copy().toList())
        }
    }

    private fun rules(): MaskingRules {
        val array = JSONArray()
        repeat(RULES) { array.put(org.json.JSONObject("""{"match":{"path_id":"zone.$it"},"action":"unmask"}""")) }
        array.put(org.json.JSONObject("""{"match":{"class":"Button"},"action":"unmask"}"""))
        array.put(
            org.json.JSONObject(
                """{"match":{"selector":"[root]>LinearLayout:eq(0)>LinearLayout:eq(3)"},"action":"mask"}""",
            ),
        )
        return MaskingRules.parse(array)
    }

    private fun heavyTree(): View {
        val list = LinearLayout(context).apply { orientation = LinearLayout.VERTICAL }
        repeat(ROWS) { row ->
            val card = LinearLayout(context).apply { orientation = LinearLayout.HORIZONTAL }
            card.addView(
                ImageView(context).apply {
                    setImageDrawable(ColorDrawable(0xFF336699.toInt()))
                },
                LinearLayout.LayoutParams(120, 120),
            )
            val texts = LinearLayout(context).apply { orientation = LinearLayout.VERTICAL }
            repeat(LABELS) { texts.addView(TextView(context).apply { text = "Row $row label $it" }) }
            val nested = FrameLayout(context)
            repeat(NESTED) { nested.addView(View(context)) }
            texts.addView(nested)
            card.addView(texts, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            card.addView(android.widget.Button(context).apply { text = "Book" })
            if (row % 8 == 0) card.addView(EditText(context))
            list.addView(card, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ROW_PX))
        }
        val root = FrameLayout(context)
        root.addView(list, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ROWS * ROW_PX))
        layout(root)
        return root
    }

    private fun layout(root: View) {
        root.measure(
            View.MeasureSpec.makeMeasureSpec(WIDTH, View.MeasureSpec.EXACTLY),
            View.MeasureSpec.makeMeasureSpec(HEIGHT, View.MeasureSpec.EXACTLY),
        )
        root.layout(0, 0, WIDTH, HEIGHT)
    }

    private fun LongArray.p(percentile: Int): Long = this[((size - 1) * percentile) / 100]

    private companion object {
        const val TAG = "PathReplayTiming"
        const val SAMPLES = 200
        const val WARMUP = 50
        const val ROWS = 40
        const val LABELS = 6
        const val NESTED = 12
        const val RULES = 20
        const val ROW_PX = 60
        const val WIDTH = 1080
        const val HEIGHT = 2400
        const val DEADLINE_NANOS = 4_000_000L
        const val MAX_P95_NANOS = 4_000_000L
    }
}
