package com.risyadul.path.autocapture

/**
 * Names the screen recorded when this Activity or Fragment resumes. Without it the screen is
 * named by [PathAutocaptureConfig.screenNamer] or the class's simple name.
 */
@Target(AnnotationTarget.CLASS)
@Retention(AnnotationRetention.RUNTIME)
@MustBeDocumented
public annotation class PathScreen(
    val name: String,
)

/** Names screens for [PathAutocapture]. */
public fun interface PathScreenNamer {
    /**
     * Returns the screen name for [screen] (an Activity or Fragment), or null for the default.
     * Use route patterns or class-level names, never argument values such as ids.
     */
    public fun nameOf(screen: Any): String?
}
