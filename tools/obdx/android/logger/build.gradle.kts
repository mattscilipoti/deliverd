// logger/build.gradle.kts: the obdx logger app. It embeds the Go core (libs/obdx-core.aar, built by
// ../build-core.sh) and adds what only Android can do: Bluetooth, the foreground service, the screen.
plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "obdx.logger"
    compileSdk = 36

    defaultConfig {
        applicationId = "obdx.logger"
        minSdk = 33
        targetSdk = 36
        versionCode = 1
        versionName = "0.1"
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
