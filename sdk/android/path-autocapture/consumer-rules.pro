# @PathScreen is read at runtime with Class.getAnnotation.
-keepattributes RuntimeVisibleAnnotations
-keep @interface com.risyadul.path.autocapture.PathScreen
# Default screen names are Fragment class names; keep them readable in minified apps.
# Activities already keep their names because the manifest references them.
-keepnames class * extends androidx.fragment.app.Fragment
