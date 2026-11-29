plugins {
    alias(libs.plugins.android.library)
    alias(libs.plugins.kotlin.android)
    `maven-publish`
}

android {
    namespace = "com.risyadul.path.replay"
    defaultConfig.testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
    testOptions.unitTests.isIncludeAndroidResources = true
    testOptions.unitTests.all { test ->
        test.systemProperty("path.specDir", rootProject.file("../../spec").absolutePath)
    }
}

dependencies {
    // Path.optInReplay() extends the path-core API.
    api(project(":path-core"))
    // Root-window tracking, the touch hook and the pathMask()/pathId() tags.
    implementation(project(":path-autocapture"))
    compileOnly(libs.androidx.annotation)
    testImplementation(libs.junit)
    testImplementation(libs.robolectric)
    testImplementation(libs.androidx.test.core)
    androidTestImplementation(libs.androidx.junit)
    androidTestImplementation(libs.androidx.runner)
    androidTestImplementation(libs.androidx.test.core)
}
