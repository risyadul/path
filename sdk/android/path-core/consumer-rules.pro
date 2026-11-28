# path-core needs no keep rules: it uses no reflection, serialization frameworks or
# class-name lookups, and its public API (com.risyadul.path.Path, PathConfig) is reached only
# through direct calls, so R8 keeps exactly what the app uses. Its ProcessLifecycleOwner observer
# implements LifecycleEventObserver, which androidx.lifecycle dispatches without reflection.
