plugins {
    alias(libs.plugins.android.library)
    alias(libs.plugins.kotlin.android)
}

val sdkVersionName = "0.1.0"

android {
    namespace = "com.risyadul.path"
    buildFeatures.buildConfig = true
    defaultConfig {
        buildConfigField("String", "SDK_VERSION", "\"$sdkVersionName\"")
    }
    testOptions.unitTests.all { test ->
        test.systemProperty("path.specDir", rootProject.file("../../spec").absolutePath)
    }
}

dependencies {
    compileOnly(libs.androidx.annotation)
    implementation(libs.androidx.lifecycle.process)
    testImplementation(libs.junit)
    testImplementation(libs.robolectric)
    testImplementation(libs.mockwebserver)
    testImplementation(libs.json.schema.validator)
}
