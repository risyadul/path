package com.risyadul.path.replay.internal.capture

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.os.Build
import androidx.annotation.WorkerThread
import com.risyadul.path.replay.internal.wire.ImageFormat
import com.risyadul.path.replay.internal.wire.ReplayRecord
import java.io.ByteArrayOutputStream

/** One copied window, already scaled to the capture size, waiting to be masked and encoded. */
internal class CopiedFrame(
    val atMs: Long,
    val bitmap: Bitmap,
    /** Window-pixel mask rectangles (left, top, right, bottom). */
    val masks: IntArray,
    /** Capture pixels per window pixel. */
    val scale: Float,
    val density: Float,
    val webpQuality: Int,
)

/**
 * Background half of a capture: paints every mask rectangle as one solid block (the whole view,
 * so word lengths never show), hashes the masked pixels to drop unchanged frames before encoding,
 * and encodes WebP (lossy on API 30+) into a reused buffer. Replay background thread only.
 */
@WorkerThread
internal class FrameProcessor {
    private val paint =
        Paint().apply {
            color = MASK_COLOR
            style = Paint.Style.FILL
            isAntiAlias = false
        }
    private val encoded = ByteArrayOutputStream(INITIAL_BUFFER)
    private var pixels = IntArray(0)
    private var lastHash = 0L
    private var hasLast = false

    /** Masks, deduplicates and encodes [frame]; returns null when it equals the previous frame. */
    fun process(frame: CopiedFrame): ReplayRecord.Frame? {
        val bitmap = frame.bitmap
        paintMasks(bitmap, frame.masks, frame.scale)
        val hash = hash(bitmap)
        val isUnchanged = hasLast && hash == lastHash
        encoded.reset()
        if (isUnchanged || !bitmap.compress(webpFormat(), frame.webpQuality, encoded)) return null
        lastHash = hash
        hasLast = true
        val pxPerDp = if (frame.density > 0f) frame.scale * frame.density else frame.scale
        return ReplayRecord.Frame(
            atMs = frame.atMs,
            image = encoded.toByteArray(),
            format = ImageFormat.WEBP,
            widthPx = bitmap.width,
            heightPx = bitmap.height,
            pxPerDp = pxPerDp,
        )
    }

    /** Forget the previous frame (new chunk stream or session) so the next one is always kept. */
    fun resetDedup() {
        hasLast = false
    }

    private fun paintMasks(
        bitmap: Bitmap,
        masks: IntArray,
        scale: Float,
    ) {
        if (masks.isEmpty()) return
        val canvas = Canvas(bitmap)
        var i = 0
        while (i + RECT_INTS <= masks.size) {
            // Round outwards so a scaled block always covers the whole view.
            canvas.drawRect(
                kotlin.math.floor(masks[i] * scale),
                kotlin.math.floor(masks[i + TOP] * scale),
                kotlin.math.ceil(masks[i + RIGHT] * scale),
                kotlin.math.ceil(masks[i + BOTTOM] * scale),
                paint,
            )
            i += RECT_INTS
        }
    }

    private fun hash(bitmap: Bitmap): Long {
        val count = bitmap.width * bitmap.height
        if (pixels.size != count) pixels = IntArray(count)
        bitmap.getPixels(pixels, 0, bitmap.width, 0, 0, bitmap.width, bitmap.height)
        var h = FNV_OFFSET
        for (pixel in pixels) {
            h = (h xor pixel.toLong()) * FNV_PRIME
        }
        return h xor count.toLong()
    }

    @Suppress("DEPRECATION")
    private fun webpFormat(): Bitmap.CompressFormat =
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            Bitmap.CompressFormat.WEBP_LOSSY
        } else {
            Bitmap.CompressFormat.WEBP
        }

    companion object {
        /** Neutral grey: visibly a mask in the player, never mistaken for content. */
        val MASK_COLOR: Int = Color.rgb(0x9E, 0x9E, 0x9E)
        private const val INITIAL_BUFFER = 32 * 1024
        private const val RECT_INTS = 4
        private const val TOP = 1
        private const val RIGHT = 2
        private const val BOTTOM = 3
        private const val FNV_OFFSET = -0x340d631b7bdddcdbL
        private const val FNV_PRIME = 0x100000001b3L
    }
}
