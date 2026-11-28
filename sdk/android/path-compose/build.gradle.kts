plugins {
    alias(libs.plugins.android.library)
    alias(libs.plugins.kotlin.android)
    alias(libs.plugins.kotlin.compose)
}

android {
    namespace = "com.risyadul.path.compose"
    buildFeatures.compose = true
}

dependencies {
    implementation(project(":path-core"))
    implementation(project(":path-autocapture"))
    compileOnly(libs.androidx.annotation)
    // Compile-only: View-only apps never pull Compose or Navigation through Path.
    compileOnly(libs.androidx.compose.ui)
    compileOnly(libs.androidx.navigation.runtime)
    testImplementation(libs.junit)
    testImplementation(libs.robolectric)
    testImplementation(libs.androidx.compose.foundation)
    testImplementation(libs.androidx.activity.compose)
    testImplementation(libs.androidx.navigation.runtime)
}
