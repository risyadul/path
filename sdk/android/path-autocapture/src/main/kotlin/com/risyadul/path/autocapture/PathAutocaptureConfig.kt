package com.risyadul.path.autocapture

/**
 * What [PathAutocapture] records. Every option is on by default.
 *
 * @property captureTaps records `$tap` and `$long_press` autocapture events from every window.
 * @property captureScreens records `screen` events when an Activity or androidx Fragment resumes.
 * @property captureDialogs also records taps in dialogs that are not shown by a DialogFragment
 *   (API 29 and later). Finding their windows reads one hidden framework field; when that fails
 *   such dialogs are skipped and everything else keeps working.
 * @property captureDeadTaps records taps that hit no clickable view (flagged `$dead_tap`).
 * @property screenNamer names screens that have no [PathScreen] annotation; return null to use
 *   the class's simple name. It runs on the main thread, so keep it cheap.
 */
public class PathAutocaptureConfig
    @JvmOverloads
    constructor(
        public val captureTaps: Boolean = true,
        public val captureScreens: Boolean = true,
        public val captureDialogs: Boolean = true,
        public val captureDeadTaps: Boolean = true,
        public val screenNamer: PathScreenNamer? = null,
    )
