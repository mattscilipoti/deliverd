// settings.gradle.kts: the Gradle build for the obdx phone apps (logger now, health later).
pluginManagement {
    repositories {
        google()
        mavenCentral()
        gradlePluginPortal()
    }
}
dependencyResolutionManagement {
    repositories {
        google()
        mavenCentral()
    }
}
rootProject.name = "obdx-android"
include(":logger")
