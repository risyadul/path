package com.risyadul.path.replay.internal.capture

import android.app.Activity
import android.graphics.Bitmap
import android.graphics.Rect
import android.os.Handler
import android.os.HandlerThread
import android.os.Looper
import android.view.PixelCopy
import android.view.View
import android.view.Window
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [28])
class PlatformPixelCopierTest {
    private val thread = HandlerThread("path-replay-test").apply { start() }
    private val handler = Handler(thread.looper)

    // Robolectric reports windowVisibility GONE for a shown Activity; devices run the default check.
    private val guard = SurfaceGuard { decor -> decor.isAttachedToWindow && decor.visibility == View.VISIBLE }
    private val window: Window =
        Robolectric
            .buildActivity(Activity::class.java)
            .setup()
            .get()
            .window
    private val bitmap = Bitmap.createBitmap(1, 1, Bitmap.Config.ARGB_8888)
    private val source = Rect(0, 0, 1080, 2400)

    @After
    fun tearDown() {
        thread.quitSafely()
    }

    @Test
    fun `before API 34 the readback runs on the replay thread with the walked source rect`() {
        val request = FakeRequest()
        val copier = PlatformPixelCopier(handler, guard, isRequestAsync = false, request = request::invoke)

        val result = Result()
        assertTrue(copier.copy(window, source, bitmap, { true }, {}, result::finish))

        assertTrue(result.await())
        assertEquals(true, result.isSuccess)
        assertSame(thread.looper, request.looper)
        assertEquals(source, request.source)
    }

    @Test
    fun `before API 34 the readback end is reported on the replay thread before the result`() {
        val request = FakeRequest()
        val copier = PlatformPixelCopier(handler, guard, isRequestAsync = false, request = request::invoke)
        var requestedOn: Looper? = null
        var isRequestedBeforeDone = false

        val result = Result()
        assertTrue(
            copier.copy(window, source, bitmap, { true }, { requestedOn = Looper.myLooper() }) { isSuccess ->
                isRequestedBeforeDone = requestedOn != null
                result.finish(isSuccess)
            },
        )

        assertTrue(result.await())
        assertSame(thread.looper, requestedOn)
        assertTrue(isRequestedBeforeDone)
    }

    @Test
    fun `before API 34 a hidden window is never requested`() {
        val request = FakeRequest()
        val copier = PlatformPixelCopier(handler, guard, isRequestAsync = false, request = request::invoke)
        window.decorView.visibility = View.GONE

        val result = Result()
        assertTrue(copier.copy(window, source, bitmap, { true }, {}, result::finish))

        assertTrue(result.await())
        assertEquals(false, result.isSuccess)
        assertNull(request.looper)
    }

    @Test
    fun `before API 34 a window without a surface reports a failed copy`() {
        val copier =
            PlatformPixelCopier(handler, guard, isRequestAsync = false) { _, _, _, _, _ ->
                throw IllegalArgumentException("Window doesn't have a backing surface!")
            }

        val result = Result()
        assertTrue(copier.copy(window, source, bitmap, { true }, {}, result::finish))

        assertTrue(result.await())
        assertEquals(false, result.isSuccess)
        assertSame(thread.looper, result.looper)
    }

    @Test
    fun `before API 34 a closing window is never requested`() {
        val request = FakeRequest()
        val copier = PlatformPixelCopier(handler, guard, isRequestAsync = false, request = request::invoke)
        guard.markClosing(window)

        val result = Result()
        assertTrue(copier.copy(window, source, bitmap, { true }, {}, result::finish))

        assertTrue(result.await())
        assertEquals(false, result.isSuccess)
        assertNull(request.looper)
    }

    @Test
    fun `a window opened again is requested again`() {
        val request = FakeRequest()
        val copier = PlatformPixelCopier(handler, guard, isRequestAsync = false, request = request::invoke)
        guard.markClosing(window)
        guard.markOpen(window)

        val result = Result()
        assertTrue(copier.copy(window, source, bitmap, { true }, {}, result::finish))

        assertTrue(result.await())
        assertEquals(true, result.isSuccess)
    }

    @Test
    fun `before API 34 a frame already stale is not read back`() {
        val request = FakeRequest()
        val copier = PlatformPixelCopier(handler, guard, isRequestAsync = false, request = request::invoke)
        var askedOn: Looper? = null

        val result = Result()
        assertTrue(
            copier.copy(window, source, bitmap, {
                askedOn = Looper.myLooper()
                false
            }, {}, result::finish),
        )

        assertTrue(result.await())
        assertEquals(false, result.isSuccess)
        assertNull(request.looper)
        assertSame(thread.looper, askedOn)
    }

    @Test
    fun `before API 34 a stopped replay thread refuses the request`() {
        val request = FakeRequest()
        val copier = PlatformPixelCopier(handler, guard, isRequestAsync = false, request = request::invoke)
        thread.quit()
        thread.join(TimeUnit.SECONDS.toMillis(2))

        assertFalse(copier.copy(window, source, bitmap, { true }, {}) { _ -> })
        assertNull(request.looper)
    }

    @Test
    fun `from API 34 the request is made on the calling thread and a missing surface fails at once`() {
        var requestLooper: Looper? = null
        val copier =
            PlatformPixelCopier(handler, guard, isRequestAsync = true) { _, _, _, _, _ ->
                requestLooper = Looper.myLooper()
                throw IllegalArgumentException("Window doesn't have a backing surface!")
            }
        var isDone = false

        assertFalse(copier.copy(window, source, bitmap, { true }, {}) { isDone = true })

        assertSame(Looper.getMainLooper(), requestLooper)
        assertFalse(isDone)
    }

    @Test
    @Config(sdk = [33])
    fun `API 33 requests off the main thread by default`() {
        val request = FakeRequest()
        val copier = PlatformPixelCopier(handler, guard, request = request::invoke)

        val result = Result()
        assertTrue(copier.copy(window, source, bitmap, { true }, {}, result::finish))

        assertTrue(result.await())
        assertSame(thread.looper, request.looper)
    }

    @Test
    @Config(sdk = [34])
    fun `API 34 requests on the calling thread by default`() {
        val request = FakeRequest()
        val copier = PlatformPixelCopier(handler, guard, request = request::invoke)

        val result = Result()
        assertTrue(copier.copy(window, source, bitmap, { true }, {}, result::finish))

        assertTrue(result.await())
        assertSame(Looper.getMainLooper(), request.looper)
        assertNull("API 34+ copies the whole window", request.source)
    }

    /** Succeeds on the listener handler, like PixelCopy, and records where it was called. */
    private class FakeRequest {
        @Volatile
        var looper: Looper? = null

        @Volatile
        var source: Rect? = null

        fun invoke(
            @Suppress("UNUSED_PARAMETER", "UnusedParameter") window: Window,
            source: Rect?,
            @Suppress("UNUSED_PARAMETER", "UnusedParameter") bitmap: Bitmap,
            listener: PixelCopy.OnPixelCopyFinishedListener,
            target: Handler,
        ) {
            looper = Looper.myLooper()
            this.source = source
            target.post { listener.onPixelCopyFinished(PixelCopy.SUCCESS) }
        }
    }

    private class Result {
        private val latch = CountDownLatch(1)

        @Volatile
        var isSuccess: Boolean? = null

        @Volatile
        var looper: Looper? = null

        fun finish(isSuccess: Boolean) {
            this.isSuccess = isSuccess
            looper = Looper.myLooper()
            latch.countDown()
        }

        fun await(): Boolean = latch.await(2, TimeUnit.SECONDS)
    }
}
