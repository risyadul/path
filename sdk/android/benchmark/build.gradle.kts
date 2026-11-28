plugins {
    alias(libs.plugins.android.test)
    alias(libs.plugins.kotlin.android)
}

android {
    namespace = "com.risyadul.path.benchmark"
    compileSdk =
        libs.versions.compileSdk
            .get()
            .toInt()

    defaultConfig {
        minSdk =
            libs.versions.minSdk
                .get()
                .toInt()
        targetSdk =
            libs.versions.targetSdk
                .get()
                .toInt()
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
    }

    // Mirrors the sample's flavors: each benchmark variant installs and measures one of them.
    flavorDimensions += "sdk"
    productFlavors {
        create("withPath") { dimension = "sdk" }
        create("withoutPath") { dimension = "sdk" }
    }

    buildTypes {
        create("benchmark") {
            signingConfig = signingConfigs.getByName("debug")
            matchingFallbacks += "release"
        }
    }

    packaging.jniLibs.keepDebugSymbols +=
        setOf(
            // These benchmark dependencies already publish stripped binaries.
            "**/libbenchmarkNative.so",
            "**/libtracing_perfetto.so",
        )

    targetProjectPath = ":sample"
    experimentalProperties["android.experimental.self-instrumenting"] = true
}

androidComponents {
    beforeVariants(selector().all()) {
        it.enable = it.buildType == "benchmark"
    }
}

dependencies {
    implementation(libs.androidx.junit)
    implementation(libs.androidx.macrobenchmark)
    implementation(libs.androidx.runner)
    implementation(libs.androidx.uiautomator)
}
