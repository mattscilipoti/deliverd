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
    implementation(files("libs/obdx-core.aar"))
}
