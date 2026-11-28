import org.jetbrains.kotlin.gradle.dsl.KotlinVersion

plugins {
    alias(libs.plugins.android.library)
    alias(libs.plugins.kotlin.android)
    `maven-publish`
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
    publishing {
        singleVariant("release") {
            withSourcesJar()
        }
    }
}

// Kotlin compilers read metadata at most one version ahead of their own. Emitting 2.1 metadata and
// depending on the 2.1 stdlib keeps path-core usable from apps that still build with Kotlin 2.0.
kotlin {
    coreLibrariesVersion = "2.1.21"
    compilerOptions {
        languageVersion.set(KotlinVersion.KOTLIN_2_1)
        apiVersion.set(KotlinVersion.KOTLIN_2_1)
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

// Local-only publication for consumer apps under test: `./gradlew :path-core:publishToMavenLocal`.
// No remote repository is configured.
publishing {
    publications {
        register<MavenPublication>("release") {
            groupId = "com.risyadul.path"
            artifactId = "path-core"
            version = "$sdkVersionName-SNAPSHOT"
            afterEvaluate { from(components["release"]) }
        }
    }
}
