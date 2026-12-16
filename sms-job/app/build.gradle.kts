import java.util.Properties

plugins {
    id("com.android.application")
}

// Release signing key, kept out of git (see README). Without it the release
// build falls back to the debug key, which differs on every computer, so
// phones could not upgrade in place.
val keystoreProps = Properties().apply {
    val f = rootProject.file("keystore.properties")
    if (f.exists()) f.inputStream().use { load(it) }
}

android {
    namespace = "com.smsjob.smstest"
    compileSdk = 34

    defaultConfig {
        applicationId = "com.smsjob.smstest"
        minSdk = 26
        targetSdk = 34
        versionCode = 3
        versionName = "1.0.1"
        // Server the app connects to; can be changed in the app by long-pressing the title.
        buildConfigField("String", "SERVER_URL", "\"https://antqr.koibox.date\"")
    }

    buildFeatures {
        buildConfig = true
    }

    signingConfigs {
        if (keystoreProps.isNotEmpty()) {
            create("release") {
                storeFile = rootProject.file(keystoreProps.getProperty("storeFile"))
                storePassword = keystoreProps.getProperty("storePassword")
                keyAlias = keystoreProps.getProperty("keyAlias")
                keyPassword = keystoreProps.getProperty("keyPassword")
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = false
            signingConfig = signingConfigs.findByName("release") ?: signingConfigs.getByName("debug")
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

dependencies {
    implementation("com.squareup.okhttp3:okhttp:4.12.0")
}
