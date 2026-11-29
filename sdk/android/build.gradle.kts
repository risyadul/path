import com.android.build.api.dsl.LibraryExtension
import com.android.build.api.variant.LibraryAndroidComponentsExtension
import io.gitlab.arturbosch.detekt.extensions.DetektExtension
import org.gradle.api.artifacts.component.ComponentIdentifier
import org.gradle.api.artifacts.component.ModuleComponentIdentifier
import org.gradle.api.artifacts.result.ResolvedComponentResult
import org.gradle.api.artifacts.result.ResolvedDependencyResult
import org.gradle.api.artifacts.result.UnresolvedDependencyResult
import org.jetbrains.kotlin.gradle.dsl.KotlinAndroidProjectExtension
import org.jetbrains.kotlin.gradle.dsl.KotlinVersion
import org.jlleitschuh.gradle.ktlint.KtlintExtension

plugins {
    base
    alias(libs.plugins.android.library) apply false
    alias(libs.plugins.android.application) apply false
    alias(libs.plugins.android.test) apply false
    alias(libs.plugins.androidx.benchmark) apply false
    alias(libs.plugins.kotlin.android) apply false
    alias(libs.plugins.kotlin.compose) apply false
    alias(libs.plugins.ktlint)
    alias(libs.plugins.detekt) apply false
    alias(libs.plugins.binary.compatibility.validator)
}

group = "com.risyadul.path"

apiValidation {
    ignoredProjects.addAll(listOf("sample", "benchmark", "microbenchmark"))
    ignoredClasses.add("com.risyadul.path.BuildConfig")
    nonPublicMarkers.add("androidx.annotation.RestrictTo")
}

abstract class CheckComposeLeak : DefaultTask() {
    @get:Input
    abstract val composeModules: MapProperty<String, List<String>>

    @TaskAction
    fun verify() {
        val leaks = composeModules.get().filterValues { it.isNotEmpty() }.toSortedMap()
        if (leaks.isNotEmpty()) {
            val details =
                leaks.entries.joinToString("\n") { (variant, modules) ->
                    "  $variant: ${modules.joinToString()}"
                }
            throw GradleException("Compose dependencies leaked onto SDK runtime classpaths:\n$details")
        }
    }
}

val checkComposeLeak by tasks.registering {
    group = LifecycleBasePlugin.VERIFICATION_GROUP
    description = "Checks SDK runtime classpaths for direct or transitive Compose dependencies."
}

tasks.check {
    dependsOn(checkComposeLeak)
}

val ktlintVersion = libs.versions.ktlint.get()
allprojects {
    apply(plugin = "org.jlleitschuh.gradle.ktlint")
    extensions.configure<KtlintExtension> {
        version.set(ktlintVersion)
    }
}

val sdkGroup = group
val sdkVersionName = providers.gradleProperty("path.sdkVersion").get()
val compileApi =
    libs.versions.compileSdk
        .get()
        .toInt()
val minApi =
    libs.versions.minSdk
        .get()
        .toInt()
val targetApi =
    libs.versions.targetSdk
        .get()
        .toInt()
val javaVersion =
    libs.versions.java
        .get()
        .toInt()

subprojects {
    apply(plugin = "io.gitlab.arturbosch.detekt")
    extensions.configure<DetektExtension> {
        buildUponDefaultConfig = true
        config.setFrom(rootProject.file("config/detekt.yml"))
    }

    plugins.withId("org.jetbrains.kotlin.android") {
        extensions.configure<KotlinAndroidProjectExtension> {
            jvmToolchain(javaVersion)
            if (plugins.hasPlugin("com.android.library")) {
                explicitApi()
            }
        }
    }

    // Local-only publication for consumer apps under test (`./gradlew publishToMavenLocal`), applied
    // to every module that declares `maven-publish`. No remote repository is configured.
    plugins.withId("maven-publish") {
        extensions.configure<LibraryExtension> {
            publishing {
                singleVariant("release") {
                    withSourcesJar()
                }
            }
        }
        // Kotlin compilers read metadata at most one version ahead of their own. Emitting 2.1
        // metadata and depending on the 2.1 stdlib keeps the SDK usable from apps on Kotlin 2.0.
        extensions.configure<KotlinAndroidProjectExtension> {
            coreLibrariesVersion = "2.1.21"
            compilerOptions {
                languageVersion.set(KotlinVersion.KOTLIN_2_1)
                apiVersion.set(KotlinVersion.KOTLIN_2_1)
            }
        }
        val artifact = name
        extensions.configure<PublishingExtension> {
            publications {
                register<MavenPublication>("release") {
                    groupId = sdkGroup.toString()
                    artifactId = artifact
                    version = "$sdkVersionName-SNAPSHOT"
                    afterEvaluate { from(components["release"]) }
                }
            }
        }
    }

    plugins.withId("com.android.library") {
        group = sdkGroup
        val moduleCheckComposeLeak =
            tasks.register<CheckComposeLeak>("checkComposeLeak") {
                group = LifecycleBasePlugin.VERIFICATION_GROUP
                description = "Checks this library's runtime classpaths for Compose dependencies."
            }
        tasks.named("check") { dependsOn(moduleCheckComposeLeak) }
        checkComposeLeak.configure { dependsOn(moduleCheckComposeLeak) }

        extensions.configure<LibraryExtension> {
            compileSdk = compileApi
            defaultConfig {
                minSdk = minApi
                consumerProguardFiles("consumer-rules.pro")
            }
            testOptions.targetSdk = targetApi
            lint {
                targetSdk = targetApi
                warningsAsErrors = true
            }
        }
        extensions.configure<LibraryAndroidComponentsExtension> {
            val modulePath = path
            onVariants { variant ->
                val runtime = variant.runtimeConfiguration
                val modules =
                    runtime.incoming.resolutionResult.rootComponent.map { root ->
                        val composeGroups = listOf("androidx.compose", "org.jetbrains.compose")
                        val pending = ArrayDeque<ResolvedComponentResult>()
                        val visited = mutableSetOf<ComponentIdentifier>()
                        val matches = sortedSetOf<String>()
                        pending.add(root)
                        while (pending.isNotEmpty()) {
                            val component = pending.removeFirst()
                            val id = component.id
                            if (!visited.add(id)) continue
                            if (id is ModuleComponentIdentifier &&
                                composeGroups.any { id.group == it || id.group.startsWith("$it.") }
                            ) {
                                matches.add(id.displayName)
                            }
                            component.dependencies.forEach { dependency ->
                                when (dependency) {
                                    is ResolvedDependencyResult -> pending.add(dependency.selected)
                                    is UnresolvedDependencyResult -> throw dependency.failure
                                }
                            }
                        }
                        matches.toList()
                    }
                moduleCheckComposeLeak.configure {
                    composeModules.put("$modulePath:${runtime.name}", modules)
                }
            }
        }
    }
}
