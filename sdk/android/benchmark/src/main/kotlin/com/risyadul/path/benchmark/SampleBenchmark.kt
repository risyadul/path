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
            val listSelector = By.res(SAMPLE_PACKAGE, "sample_list")
            val list = checkNotNull(device.wait(Until.findObject(listSelector), VIEW_TIMEOUT_MS))
            list.setGestureMargin(device.displayWidth / GESTURE_MARGIN_DIVISOR)
            list.fling(Direction.DOWN)
            device.waitForIdle()
        }

    private companion object {
        const val SAMPLE_PACKAGE = "com.risyadul.path.sample"
        const val ITERATIONS = 5
        const val VIEW_TIMEOUT_MS = 5_000L
        const val GESTURE_MARGIN_DIVISOR = 5
    }
}
