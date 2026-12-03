// app/build.gradle.kts: the triplog phone app. It embeds the Go side (libs/triplog-core.aar, built by
// ../build-core.sh) and adds what only Android can do: the screen, GPS and the odometer from the obdx logger.
plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "triplog.phone"
    compileSdk = 36

    defaultConfig {
        applicationId = "triplog.phone"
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
    implementation(files("libs/triplog-core.aar"))
}
