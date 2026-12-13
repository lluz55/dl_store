import java.io.FileInputStream
import java.util.Properties

plugins {
    id("com.android.application")
    // The Flutter Gradle Plugin must be applied after the Android and Kotlin Gradle plugins.
    id("dev.flutter.flutter-gradle-plugin")
}

// Release signing: android/key.properties (gitignored). On this machine it is
// a symlink to the dl_launcher's, so every app shares one key. A relative
// storeFile is resolved like the original project would (its android/app
// folder, then the folder of the real properties file).
val keyPropsLink = rootProject.file("key.properties")
val keyProps = Properties()
var keyStore: File? = null
if (keyPropsLink.exists()) {
    val real = keyPropsLink.toPath().toRealPath().toFile()
    FileInputStream(real).use { keyProps.load(it) }
    val sf = keyProps.getProperty("storeFile")
    if (sf != null) {
        val f = File(sf)
        keyStore = when {
            f.isAbsolute -> f
            File(real.parentFile, "app/$sf").exists() -> File(real.parentFile, "app/$sf")
            else -> File(real.parentFile, sf)
        }
    }
}

android {
    namespace = "com.lluz.dl_store"
    compileSdk = 37
    ndkVersion = flutter.ndkVersion

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
        // flutter_local_notifications uses java.time on older Android.
        isCoreLibraryDesugaringEnabled = true
    }

    signingConfigs {
        if (keyStore != null) {
            create("release") {
                keyAlias = keyProps.getProperty("keyAlias")
                keyPassword = keyProps.getProperty("keyPassword")
                storeFile = keyStore
                storePassword = keyProps.getProperty("storePassword")
            }
        }
    }

    defaultConfig {
        applicationId = "com.lluz.dl_store"
        minSdk = 26
        targetSdk = flutter.targetSdkVersion
        versionCode = flutter.versionCode
        versionName = flutter.versionName
    }

    buildTypes {
        release {
            signingConfig = if (keyStore != null) {
                signingConfigs.getByName("release")
            } else {
                logger.warn("dl_store: android/key.properties not found, release APK signed with the DEBUG key (the store will refuse it as an update)")
                signingConfigs.getByName("debug")
            }
        }
    }
}

kotlin {
    compilerOptions {
        jvmTarget = org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17
    }
}

dependencies {
    coreLibraryDesugaring("com.android.tools:desugar_jdk_libs:2.1.5")
}

flutter {
    source = "../.."
}
