package com.risyadul.path.replay.internal.capture

import android.graphics.Bitmap
import android.graphics.Color
import com.risyadul.path.replay.internal.wire.ImageFormat
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class FrameProcessorTest {
    private fun bitmap(color: Int = Color.WHITE) =
        Bitmap.createBitmap(100, 200, Bitmap.Config.ARGB_8888).apply { eraseColor(color) }

    private fun frame(
        bitmap: Bitmap,
        masks: IntArray = intArrayOf(),
    ) = CopiedFrame(1_000L, bitmap, masks, scale = 0.5f, density = 2f, webpQuality = 40)

    @Test
    fun `mask rectangles are painted as solid scaled blocks`() {
        val bitmap = bitmap()
        // Window pixels 20..60 × 40..100 become capture pixels 10..30 × 20..50.
        FrameProcessor().process(frame(bitmap, intArrayOf(20, 40, 60, 100)))
        assertEquals(FrameProcessor.MASK_COLOR, bitmap.getPixel(10, 20))
        assertEquals(FrameProcessor.MASK_COLOR, bitmap.getPixel(29, 49))
        assertEquals(Color.WHITE, bitmap.getPixel(30, 50))
        assertEquals(Color.WHITE, bitmap.getPixel(9, 20))
    }

    @Test
    fun `frames are encoded as webp with their scale`() {
        val record = checkNotNull(FrameProcessor().process(frame(bitmap())))
        assertEquals(ImageFormat.WEBP, record.format)
        assertEquals(100, record.widthPx)
        assertEquals(200, record.heightPx)
        assertEquals(1f, record.pxPerDp)
        assertTrue(record.image.size > 12)
        assertEquals("RIFF", String(record.image, 0, 4, Charsets.US_ASCII))
        assertEquals("WEBP", String(record.image, 8, 4, Charsets.US_ASCII))
    }

    @Test
    fun `unchanged frames are dropped until reset`() {
        val processor = FrameProcessor()
        assertNotNull(processor.process(frame(bitmap())))
        assertNull(processor.process(frame(bitmap())))
        assertNotNull(processor.process(frame(bitmap(Color.BLACK))))
        processor.resetDedup()
        assertNotNull(processor.process(frame(bitmap(Color.BLACK))))
    }

    @Test
    fun `changes under a mask do not produce a new frame`() {
        val processor = FrameProcessor()
        val masks = intArrayOf(0, 0, 200, 400)
        assertNotNull(processor.process(frame(bitmap(Color.WHITE), masks)))
        assertNull(processor.process(frame(bitmap(Color.RED), masks)))
    }
}
