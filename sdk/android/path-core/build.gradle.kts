plugins {
    alias(libs.plugins.android.library)
    alias(libs.plugins.kotlin.android)
}

android {
    namespace = "com.risyadul.path"
    buildFeatures.buildConfig = true
}

dependencies {
    compileOnly(libs.androidx.annotation)
    testImplementation(libs.junit)
}
