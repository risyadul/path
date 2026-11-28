plugins {
    alias(libs.plugins.android.library)
    alias(libs.plugins.kotlin.android)
}

android {
    namespace = "com.risyadul.path.replay"
}

dependencies {
    implementation(project(":path-core"))
}
