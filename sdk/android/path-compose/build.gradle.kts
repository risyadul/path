plugins {
    alias(libs.plugins.android.library)
    alias(libs.plugins.kotlin.android)
}

android {
    namespace = "com.risyadul.path.compose"
}

dependencies {
    implementation(project(":path-core"))
    compileOnly(libs.androidx.compose.ui)
}
