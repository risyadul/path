plugins {
    alias(libs.plugins.android.library)
    alias(libs.plugins.kotlin.android)
    `maven-publish`
}

val sdkVersionName = providers.gradleProperty("path.sdkVersion").get()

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
    testCompileOnly(libs.androidx.annotation)
    testImplementation(libs.junit)
    testImplementation(libs.robolectric)
    testImplementation(libs.mockwebserver)
    testImplementation(libs.json.schema.validator)
}
