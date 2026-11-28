package com.risyadul.path.internal

/** Immutable snapshots handed from caller threads to the worker. [at] is wall-clock millis at the call. */
internal sealed interface Command {
    class Track(
        val at: Long,
        val name: String,
        val properties: Map<String, Any?>?,
    ) : Command

    class Screen(
        val at: Long,
        val name: String,
        val properties: Map<String, Any?>?,
    ) : Command

    class Identify(
        val at: Long,
        val userId: String,
        val traits: Map<String, Any?>?,
    ) : Command

    class Alias(
        val at: Long,
        val userId: String,
        val previousId: String?,
    ) : Command

    class Register(
        val properties: Map<String, Any?>,
    ) : Command

    class Unregister(
        val name: String,
    ) : Command

    class Foreground(
        val at: Long,
        val isForeground: Boolean,
    ) : Command

    /** An event built on the worker by a capture module ([payload] runs there). */
    class Capture(
        val at: Long,
        val payload: com.risyadul.path.internal.capture.CapturePayload,
    ) : Command

    object Reset : Command

    object OptIn : Command

    object OptOut : Command

    object Flush : Command

    object NetworkAvailable : Command
}
