plugins {
    alias(libs.plugins.android.library)
    alias(libs.plugins.kotlin.android)
    `maven-publish`
}

android {
    namespace = "com.risyadul.path.autocapture"
    defaultConfig.testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
    testOptions.unitTests.isIncludeAndroidResources = true
    testOptions.unitTests.all { test ->
        test.systemProperty("path.specDir", rootProject.file("../../spec").absolutePath)
    }
}

dependencies {
    implementation(project(":path-core"))
    compileOnly(libs.androidx.annotation)
    // Optional integrations: used only when the app already ships these libraries.
    compileOnly(libs.androidx.fragment)
    compileOnly(libs.okhttp)
    testImplementation(libs.junit)
    testImplementation(libs.robolectric)
    testImplementation(libs.androidx.fragment)
    testImplementation(libs.androidx.test.core)
    testImplementation(libs.okhttp)
    testImplementation(libs.mockwebserver)
    testImplementation(libs.json.schema.validator)
    androidTestImplementation(libs.androidx.junit)
    androidTestImplementation(libs.androidx.runner)
}
