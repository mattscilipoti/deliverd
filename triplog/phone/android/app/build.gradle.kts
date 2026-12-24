// app/build.gradle.kts: the triplog phone app. It embeds the Go side (libs/triplog-core.aar, built by
// ../build-core.sh) and adds what only Android can do: the screen, GPS and the odometer from the obdx logger.
import java.time.ZoneOffset
import java.time.ZonedDateTime
import java.time.format.DateTimeFormatter

plugins {
    id("com.android.application")
}

// The version says which build is installed: "0.1+<git commit>[-dirty].<UTC build time>". It is shown at the bottom of the
// app's screen and by `adb shell dumpsys package triplog.phone | grep versionName`. -dirty: triplog had uncommitted changes.
fun git(vararg args: String): String = try {
    val p = ProcessBuilder(listOf("git") + args).directory(rootDir).redirectErrorStream(true).start()
    p.inputStream.bufferedReader().readText().trim().also { p.waitFor() }
} catch (e: Exception) { "" }
val stamp: String = run {
    val commit = git("rev-parse", "--short", "HEAD").ifEmpty { "nogit" }
    val dirty = if (git("status", "--porcelain", "--", "../../../triplog").isNotEmpty()) "-dirty" else ""
    val time = ZonedDateTime.now(ZoneOffset.UTC).format(DateTimeFormatter.ofPattern("yyyyMMdd-HHmm"))
    "0.1+$commit$dirty.$time"
}

android {
    namespace = "triplog.phone"
    compileSdk = 36

    // A fixed debug key (../debug.keystore, password "android", not a secret): the container's own ~/.android key changes
    // when the container is rebuilt, and then the phone refuses the update ("signatures do not match").
    signingConfigs {
        getByName("debug") {
            storeFile = file("../debug.keystore"); storePassword = "android"; keyAlias = "androiddebugkey"; keyPassword = "android"
        }
    }

    defaultConfig {
        applicationId = "triplog.phone"
        minSdk = 33
        targetSdk = 36
        versionCode = 1
        versionName = stamp
        ndk { abiFilters += "arm64-v8a" }
    }
    buildFeatures { buildConfig = true }
    // Two builds that install side by side (different application ids, so different data, Keystore and sync connection):
    //   debug (triplog.phone)      the real app, with the real trip data. Built by ./build.sh.
    //   dev   (triplog.phone.dev)  for trying things, with its own data (./install.sh --dev --seed pushes ../devdata). Shows "DEV" on screen.
    // Both are signed with the fixed debug key, so the obdx logger's odometer provider (a signature permission) answers both.
    buildTypes {
        getByName("debug") {
            manifestPlaceholders["appLabel"] = "triplog"
            buildConfigField("boolean", "DEV", "false")
        }
        create("dev") {
            initWith(getByName("debug"))
            applicationIdSuffix = ".dev"
            versionNameSuffix = "-dev"
            manifestPlaceholders["appLabel"] = "triplog (dev)"
            buildConfigField("boolean", "DEV", "true")
            signingConfig = signingConfigs.getByName("debug")
            matchingFallbacks += "debug"
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

kotlin {
    compilerOptions { jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17) }
}

dependencies {
    implementation(files("libs/triplog-core.aar"))
    testImplementation("junit:junit:4.13.2") // JVM tests of the plain-Kotlin rules (src/test); run: ./gradlew :app:testDebugUnitTest
}
