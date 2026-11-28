package com.risyadul.path.benchmark

import androidx.benchmark.macro.FrameTimingMetric
import androidx.benchmark.macro.StartupMode
import androidx.benchmark.macro.StartupTimingMetric
import androidx.benchmark.macro.junit4.MacrobenchmarkRule
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.uiautomator.By
import androidx.test.uiautomator.Direction
import androidx.test.uiautomator.Until
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.util.regex.Pattern

/**
 * Start-up and frame timing of the sample. Run it for both flavors (`withPath`, `withoutPath`)
 * and compare: the difference is Path's cost. [SAMPLE_PACKAGE] comes from the flavor.
 */
@RunWith(AndroidJUnit4::class)
class SampleBenchmark {
    @get:Rule
    val benchmark = MacrobenchmarkRule()

    @Test
    fun coldStartup() =
        benchmark.measureRepeated(
            packageName = SAMPLE_PACKAGE,
            metrics = listOf(StartupTimingMetric()),
            iterations = ITERATIONS,
            startupMode = StartupMode.COLD,
            setupBlock = { pressHome() },
        ) {
            startActivityAndWait()
        }

    @Test
    fun scrollFrames() =
        benchmark.measureRepeated(
            packageName = SAMPLE_PACKAGE,
            metrics = listOf(FrameTimingMetric()),
            iterations = ITERATIONS,
            setupBlock = {
                killProcess()
                startActivityAndWait()
            },
        ) {
            // Resource names keep the sample's namespace in both flavors, whatever the application id.
            val listSelector = By.res(Pattern.compile(".*:id/sample_list"))
            val list = checkNotNull(device.wait(Until.findObject(listSelector), VIEW_TIMEOUT_MS))
            list.setGestureMargin(device.displayWidth / GESTURE_MARGIN_DIVISOR)
            list.fling(Direction.DOWN)
            device.waitForIdle()
        }

    /**
     * Tap-heavy flow for autocapture: opts in, then taps buttons and list rows. Compare its frame
     * timing between the `withPath` and `withoutPath` flavors to see the per-tap cost.
     */
    @Test
    fun tapFrames() =
        benchmark.measureRepeated(
            packageName = SAMPLE_PACKAGE,
            metrics = listOf(FrameTimingMetric()),
            iterations = ITERATIONS,
            setupBlock = {
                killProcess()
                startActivityAndWait()
                checkNotNull(device.wait(Until.findObject(By.text("Opt in")), VIEW_TIMEOUT_MS)).click()
                device.waitForIdle()
            },
        ) {
            val track = checkNotNull(device.wait(Until.findObject(By.text("Track")), VIEW_TIMEOUT_MS))
            repeat(TAPS) {
                track.click()
                device.findObject(By.text("Sample row ${it % ROWS_ON_SCREEN + 1}"))?.click()
            }
            device.waitForIdle()
        }

    private companion object {
        const val TAPS = 20
        const val ROWS_ON_SCREEN = 8
        const val ITERATIONS = 5
        const val VIEW_TIMEOUT_MS = 5_000L
        const val GESTURE_MARGIN_DIVISOR = 5
    }
}
