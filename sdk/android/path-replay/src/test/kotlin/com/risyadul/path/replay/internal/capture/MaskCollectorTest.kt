package com.risyadul.path.replay.internal.capture

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.drawable.BitmapDrawable
import android.graphics.drawable.ColorDrawable
import android.text.InputType
import android.view.SurfaceView
import android.view.TextureView
import android.view.View
import android.view.ViewGroup
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import androidx.test.core.app.ApplicationProvider
import com.risyadul.path.autocapture.pathId
import com.risyadul.path.autocapture.pathMask
import com.risyadul.path.replay.R
import com.risyadul.path.replay.internal.config.MaskingRules
import com.risyadul.path.replay.pathUnmask
import org.json.JSONArray
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import androidx.compose.ui.platform.AndroidComposeView as FakeComposeView
import com.risyadul.path.autocapture.R as AutocaptureR

@RunWith(RobolectricTestRunner::class)
class MaskCollectorTest {
    private val context: Context = ApplicationProvider.getApplicationContext()
    private val collector = MaskCollector(MaskTags(AutocaptureR.id.path_mask, R.id.path_unmask))
    private val farDeadline get() = System.nanoTime() + 10_000_000_000L

    private fun text(label: String = "Secret") = TextView(context).apply { text = label }

    private fun image() = ImageView(context).apply { setImageDrawable(ColorDrawable(0xFF00FF00.toInt())) }

    /** A vertical column of children, each 100 px tall, laid out in a 400×1000 px root. */
    private fun column(vararg children: View): LinearLayout {
        val root = LinearLayout(context).apply { orientation = LinearLayout.VERTICAL }
        children.forEach { root.addView(it, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ROW)) }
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

    private fun collect(
        root: View,
        rules: MaskingRules = MaskingRules.EMPTY,
    ): List<List<Int>> {
        val rects = MaskRects()
        assertTrue(collector.collect(root, rules, farDeadline, rects, AutocaptureR.id.path_element_id))
        return rects.copy().toList().chunked(4)
    }

    private fun row(index: Int) = listOf(0, index * ROW, WIDTH, (index + 1) * ROW)

    @Test
    fun `class rule decisions are cached per class and dropped when the rules change`() {
        val unmaskText = MaskingRules.parse(JSONArray("""[{"match":{"class":"TextView"},"action":"unmask"}]"""))
        val maskNothing = MaskingRules.parse(JSONArray("""[{"match":{"class":"ImageView"},"action":"unmask"}]"""))
        val root = column(text(), text())
        assertEquals(emptyList<List<Int>>(), collect(root, unmaskText))
        assertEquals(emptyList<List<Int>>(), collect(root, unmaskText))
        assertEquals(listOf(row(0), row(1)), collect(root, maskNothing))
    }

    @Test
    fun `only a walk that fills its caches is warming up`() {
        val root = column(text(), image())
        collect(root)
        assertTrue(collector.wasWarmingUp)
        collect(root)
        assertFalse(collector.wasWarmingUp)
        val rules = MaskingRules.parse(JSONArray("""[{"match":{"class":"TextView"},"action":"unmask"}]"""))
        collect(root, rules)
        assertTrue("class names are resolved for the rules", collector.wasWarmingUp)
        collect(root, rules)
        assertFalse(collector.wasWarmingUp)
    }

    @Test
    fun `text images and inputs are masked by default`() {
        val root = column(text(), image(), EditText(context), View(context), text(label = ""))
        assertEquals(listOf(row(0), row(1), row(2)), collect(root))
    }

    @Test
    fun `unmask shows text and images but not inputs`() {
        val root = column(text(), image(), EditText(context)).apply { pathUnmask() }
        assertEquals(listOf(row(2)), collect(root))
    }

    @Test
    fun `an input is unmasked only by its own decision and never when it is a password`() {
        val plain = EditText(context).apply { pathUnmask() }
        val password =
            EditText(context).apply {
                inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD
                pathUnmask()
            }
        val passwordText =
            TextView(context).apply {
                text = "hunter2"
                inputType = InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_VARIATION_PASSWORD
                pathUnmask()
            }
        assertEquals(listOf(row(1), row(2)), collect(column(plain, password, passwordText)))
    }

    @Test
    fun `a view-specific unmask beats a parent mask`() {
        val shown = text().apply { pathUnmask() }
        val group =
            LinearLayout(context).apply {
                orientation = LinearLayout.VERTICAL
                pathMask()
                addView(View(context), LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ROW))
                addView(shown, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ROW))
            }
        val root = FrameLayout(context)
        root.addView(group, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 2 * ROW))
        layout(root)
        // The plain child inherits the mask; the unmasked text stays visible.
        assertEquals(listOf(row(0)), collect(root))
    }

    @Test
    fun `a mask on the same view beats its unmask`() {
        val root = column(text().apply { pathUnmask() }.apply { pathMask() })
        assertEquals(listOf(row(0)), collect(root))
    }

    @Test
    fun `string tags mask and unmask`() {
        val custom = View(context).apply { tag = MaskTags.MASK_TAG }
        val shown = text().apply { tag = MaskTags.UNMASK_TAG }
        assertEquals(listOf(row(0)), collect(column(custom, shown)))
    }

    @Test
    fun `video surfaces are masked and not walked`() {
        // WebView is covered by the instrumented test: Robolectric's WebView never lays out.
        val root = column(SurfaceView(context), TextureView(context))
        assertEquals(listOf(row(0), row(1)), collect(root))
    }

    @Test
    fun `invisible and off-screen views are skipped`() {
        val hidden = text().apply { visibility = View.INVISIBLE }
        val root = column(hidden, text())
        root.getChildAt(1).offsetTopAndBottom(HEIGHT * 2)
        assertEquals(emptyList<List<Int>>(), collect(root))
    }

    @Test
    fun `scrolled parents shift child rectangles`() {
        val root = column(text(), text())
        root.scrollTo(0, 50)
        assertEquals(listOf(listOf(0, 0, WIDTH, 50), listOf(0, 50, WIDTH, 150)), collect(root))
    }

    @Test
    fun `rotated views mask their whole transformed bounds once`() {
        val card =
            LinearLayout(context).apply {
                orientation = LinearLayout.VERTICAL
                rotation = 45f
                addView(text(), LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ROW / 2))
                addView(text(), LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ROW / 2))
            }
        val rects = collect(column(card))
        assertEquals(1, rects.size)
        val rect = rects.single()
        val left = rect[0]
        val top = rect[1]
        val right = rect[2]
        val bottom = rect[3]
        // The turned card reaches outside its 100 px row; one block covers it and its children.
        assertTrue("rotated bounds: $rects", left < 200 && right > 200 && top < 0 && bottom > ROW)
    }

    @Test
    fun `an inherited unmask never reveals opaque content`() {
        // WebView shares this path (its kind is opaque) but Robolectric's WebView never lays out.
        val root = column(SurfaceView(context), TextureView(context), FakeComposeView(context)).apply { pathUnmask() }
        assertEquals(listOf(row(0), row(1), row(2)), collect(root))
    }

    @Test
    fun `an unmask on the opaque view itself reveals it`() {
        val surface = SurfaceView(context).apply { pathUnmask() }
        val compose = FakeComposeView(context).apply { pathUnmask() }
        assertEquals(listOf(row(1)), collect(column(surface, TextureView(context), compose)))
    }

    @Test
    fun `an inherited unmask from a rule never reveals opaque content`() {
        val root = column(SurfaceView(context), text())
        val rules = MaskingRules.parse(JSONArray("""[{"match":{"selector":"[root]"},"action":"unmask"}]"""))
        assertEquals(listOf(row(0)), collect(root, rules))
    }

    /** An app view that draws its own content. */
    private class Chart(
        context: Context,
    ) : View(context) {
        override fun onDraw(canvas: Canvas) {
            canvas.drawColor(0xFF000000.toInt())
        }
    }

    /** An app group that draws over its children. */
    private class Badged(
        context: Context,
    ) : FrameLayout(context) {
        override fun dispatchDraw(canvas: Canvas) {
            super.dispatchDraw(canvas)
            canvas.drawColor(0x80000000.toInt())
        }
    }

    /** An app subclass that draws nothing of its own. */
    private class PlainCard(
        context: Context,
    ) : FrameLayout(context)

    private class PlainChart(
        context: Context,
    ) : View(context)

    @Test
    fun `custom-drawn app views are masked by default and shown by an unmask`() {
        val root = column(Chart(context), Chart(context).apply { pathUnmask() }, PlainChart(context))
        assertEquals(listOf(row(0)), collect(root))
    }

    @Test
    fun `a class still being checked off the main thread is masked until the answer arrives`() {
        val queued = ArrayList<Runnable>()
        val deferred =
            MaskCollector(
                MaskTags(AutocaptureR.id.path_mask, R.id.path_unmask),
                customDrawn = CustomDrawnClasses(queued::add),
            )
        val root = column(PlainChart(context))
        val rects = MaskRects()

        assertTrue(deferred.collect(root, MaskingRules.EMPTY, farDeadline, rects))
        assertEquals("masked while unknown", listOf(row(0)), rects.copy().toList().chunked(4))
        assertEquals(1, queued.size)

        assertTrue(deferred.collect(root, MaskingRules.EMPTY, farDeadline, rects))
        assertEquals("queued once", 1, queued.size)

        queued.forEach(Runnable::run)
        assertTrue(deferred.collect(root, MaskingRules.EMPTY, farDeadline, rects))
        assertEquals("a plain view is shown once known", 0, rects.count)
    }

    @Test
    fun `custom-drawn app groups mask their whole bounds`() {
        val group = Badged(context).apply { addView(View(context), FrameLayout.LayoutParams(10, 10)) }
        val plain = PlainCard(context).apply { addView(View(context), FrameLayout.LayoutParams(10, 10)) }
        assertEquals(listOf(row(0)), collect(column(group, plain)))
    }

    @Test
    fun `a group masked on itself paints its whole bounds`() {
        val group =
            FrameLayout(context).apply {
                pathMask()
                addView(text(), FrameLayout.LayoutParams(50, 20))
                addView(View(context), FrameLayout.LayoutParams(10, 10))
            }
        assertEquals(listOf(row(0)), collect(column(group)))
    }

    @Test
    fun `a masked group with an unmasked descendant masks children one by one`() {
        val shown = text().apply { pathUnmask() }
        val hidden = text()
        val group =
            LinearLayout(context).apply {
                orientation = LinearLayout.VERTICAL
                pathMask()
                addView(hidden, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ROW / 2))
                addView(shown, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ROW / 2))
            }
        assertEquals(listOf(listOf(0, 0, WIDTH, ROW / 2)), collect(column(group)))
    }

    @Test
    fun `bitmap backgrounds are masked unless unmasked`() {
        val bitmap = Bitmap.createBitmap(4, 4, Bitmap.Config.ARGB_8888)
        val photo = View(context).apply { background = BitmapDrawable(context.resources, bitmap) }
        val shown =
            View(context).apply {
                background = BitmapDrawable(context.resources, bitmap)
                pathUnmask()
            }
        val plain = View(context).apply { background = ColorDrawable(0xFF0000FF.toInt()) }
        assertEquals(listOf(row(0)), collect(column(photo, shown, plain)))
    }

    @Test
    fun `content inside a scaled parent is masked even when its untransformed bounds are clipped`() {
        // The card starts at x = 300 and is 200 px wide but scaled to half around its top-left
        // corner, so its child at x = 150..200 is drawn at 375..400 inside the 400 px root. Its
        // untransformed bounds (450..500) lie outside the root.
        val child = text()
        val card =
            FrameLayout(context).apply {
                pivotX = 0f
                pivotY = 0f
                scaleX = 0.5f
                scaleY = 0.5f
                addView(child, FrameLayout.LayoutParams(50, 50).apply { leftMargin = 150 })
            }
        val root = FrameLayout(context)
        root.addView(card, FrameLayout.LayoutParams(200, 200).apply { leftMargin = 300 })
        layout(root)
        val rects = collect(root)
        assertEquals(1, rects.size)
        val rect = rects.single()
        assertTrue("transformed bounds: $rects", rect[0] <= 375 && rect[2] >= 400 && rect[1] <= 0 && rect[3] >= 25)
    }

    @Test
    fun `remote rules mask and unmask by class path id and selector`() {
        val pay = text("Pay").apply { pathId("checkout.pay") }
        val banner = image()
        val root = column(pay, banner, text("Total"))
        val rules =
            MaskingRules.parse(
                JSONArray(
                    """[
                      {"match":{"path_id":"checkout.pay"},"action":"unmask"},
                      {"match":{"selector":"[root]>ImageView:eq(1)"},"action":"unmask"}
                    ]""",
                ),
            )
        assertEquals(listOf(row(2)), collect(root, rules))
    }

    @Test
    fun `mask-all fallback masks every leaf`() {
        val shown = View(context).apply { pathUnmask() }
        val rules = MaskingRules.parse(JSONArray("""[{"match":{"future_key":"x"},"action":"mask"}]"""))
        assertTrue(rules.isMaskAll)
        assertEquals(listOf(row(0), row(1)), collect(column(shown, View(context)), rules))
    }

    @Test
    fun `the walk aborts at its deadline`() {
        val root = column(*Array(40) { text() })
        val rects = MaskRects()
        val expired = MaskCollector(MaskTags(AutocaptureR.id.path_mask, R.id.path_unmask)) { Long.MAX_VALUE / 2 }
        assertFalse(expired.collect(root, MaskingRules.EMPTY, 0L, rects))
        assertTrue(rects.isAborted)
    }

    private companion object {
        const val WIDTH = 400
        const val HEIGHT = 1000
        const val ROW = 100
    }
}
