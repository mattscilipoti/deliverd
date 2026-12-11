import java.time.Instant
import java.time.temporal.ChronoUnit

// logger/build.gradle.kts: the obdx logger app. It embeds the Go core (libs/obdx-core.aar, built by
// ../build-core.sh) and adds what only Android can do: Bluetooth, the foreground service, the screen.
//
// The core can never be stale: the buildCore task rebuilds it whenever one of the Go files it is built from changes
// (../core-stamp.sh --files lists them), and every assemble depends on it. The app's versionName carries the core's
// source hash, so ../check-installed.sh can tell from the phone whether it runs the current Go code.
plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

val coreScript = file("../core-stamp.sh").path
fun script(vararg args: String) = providers.exec { commandLine("bash", coreScript, *args) }.standardOutput.asText.get().trim()
val coreHash = script("--hash")
// For hosts without Go (check-installed.sh, install-pixel-debug.sh): the hash this build's core was made from, as of the last build.
file("build").mkdirs()
file("build/core-hash.txt").writeText(coreHash + "\n")

val buildCore by tasks.registering(Exec::class) {
    description = "Builds the Go core (libs/obdx-core.aar) when the Go source it is built from has changed."
    val obdx = file("../..")
    inputs.files(script("--files").lines().filter { it.isNotBlank() }.map { obdx.resolve(it) })
    inputs.files(file("../build-core.sh"), file("../core-stamp.sh"))
    outputs.file("libs/obdx-core.aar")
    commandLine("bash", file("../build-core.sh").path)
}
tasks.named("preBuild") { dependsOn(buildCore) }

android {
    namespace = "obdx.logger"
    compileSdk = 36

    defaultConfig {
        applicationId = "obdx.logger"
        minSdk = 33
        targetSdk = 36
        versionCode = 1
        versionName = "0.1+core.$coreHash"
        ndk { abiFilters += "arm64-v8a" }
        // When the app (Kotlin and resources) was built. The core's own stamp only changes when the Go code does, so this line is
        // the one that shows an install is the newest build.
        buildConfigField("String", "APP_BUILT", "\"" + Instant.now().truncatedTo(ChronoUnit.SECONDS) + "\"")
    }
    buildFeatures { buildConfig = true }
    // One debug key kept in the repo (a debug key is not a secret), so a rebuilt container signs with the same key and
    // the phone accepts the update. Android refuses an update signed with another key unless the app is uninstalled,
    // which deletes its recordings.
    signingConfigs {
        getByName("debug") {
            storeFile = file("../debug.keystore")
            storePassword = "android"
            keyAlias = "androiddebugkey"
            keyPassword = "android"
        }
    }
    testOptions { unitTests.isReturnDefaultValues = true } // android.util.Log and friends return defaults in JVM tests
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

kotlin {
    compilerOptions { jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17) }
}

dependencies {
    implementation(files("libs/obdx-core.aar"))
    testImplementation("junit:junit:4.13.2") // JVM tests of the plain-Kotlin rules (src/test); run: ./gradlew :logger:testDebugUnitTest
}
