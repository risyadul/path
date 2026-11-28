plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.android)
}

val pathEndpoint = providers.gradleProperty("path.endpoint").getOrElse("http://10.0.2.2:18080")
val pathWriteKey = providers.gradleProperty("path.writeKey").getOrElse("path_sample_local_dev_key")

fun buildConfigString(value: String): String = "\"" + value.replace("\\", "\\\\").replace("\"", "\\\"") + "\""

android {
    namespace = "com.risyadul.path.sample"
    buildFeatures.buildConfig = true
    compileSdk =
        libs.versions.compileSdk
            .get()
            .toInt()

    defaultConfig {
        applicationId = namespace
        minSdk =
            libs.versions.minSdk
                .get()
                .toInt()
        targetSdk =
            libs.versions.targetSdk
                .get()
                .toInt()
        buildConfigField("String", "PATH_ENDPOINT", buildConfigString(pathEndpoint))
        buildConfigField("String", "PATH_WRITE_KEY", buildConfigString(pathWriteKey))
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"))
        }
        create("benchmark") {
            initWith(getByName("release"))
            signingConfig = signingConfigs.getByName("debug")
            matchingFallbacks += "release"
        }
    }

    lint {
        warningsAsErrors = true
        checkDependencies = true
    }
}

dependencies {
    implementation(project(":path-core"))
    implementation(project(":path-autocapture"))
    implementation(project(":path-replay"))
    implementation(project(":path-compose"))
    "benchmarkImplementation"(libs.androidx.profileinstaller)
}
