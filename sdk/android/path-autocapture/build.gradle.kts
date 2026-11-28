plugins {
    alias(libs.plugins.android.library)
    alias(libs.plugins.kotlin.android)
}

android {
    namespace = "com.risyadul.path.autocapture"
}

dependencies {
    implementation(project(":path-core"))
    testImplementation(libs.junit)
}
