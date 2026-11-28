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
        versionCode = 1
        versionName = "0.1.0"
        buildConfigField("String", "PATH_ENDPOINT", buildConfigString(pathEndpoint))
        buildConfigField("String", "PATH_WRITE_KEY", buildConfigString(pathWriteKey))
    }

    flavorDimensions += "sdk"
    productFlavors {
        create("withPath") {
            dimension = "sdk"
        }
        // The same app without Path, for with/without Macrobenchmark comparisons.
        create("withoutPath") {
            dimension = "sdk"
            applicationIdSuffix = ".nopath"
        }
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
    "withPathImplementation"(project(":path-core"))
    "withPathImplementation"(project(":path-autocapture"))
    "withPathImplementation"(project(":path-replay"))
    "withPathImplementation"(project(":path-compose"))
    "withPathImplementation"(libs.androidx.recyclerview)
    "benchmarkImplementation"(libs.androidx.profileinstaller)
}
