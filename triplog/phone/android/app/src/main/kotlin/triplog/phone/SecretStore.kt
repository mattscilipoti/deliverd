// SecretStore.kt: where the sync secret, the GitHub token, the device id and the counters are kept on the phone.
// One small JSON map, encrypted with AES-256-GCM under a key that lives in the Android Keystore (the key never
// leaves it and cannot be copied off the phone), in a file in the app's private folder that is left out of Android
// backup (res/xml/backup_rules.xml, data_extraction_rules.xml).
// The Jetpack security-crypto library (EncryptedSharedPreferences, EncryptedFile) is deprecated with no shipped
// replacement, so this uses the platform classes directly.
//
// What it protects against: another app, or someone reading the files off the phone or out of a backup: they get
// ciphertext, and the key is not theirs. What it does not: malware running inside this app's own process, a rooted
// or compromised phone (it can ask the Keystore to decrypt as this app), or someone who unlocks the phone and uses
// the app. The secret decrypts the trip data in the repository, and the token writes to it.
package triplog.phone

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import org.json.JSONObject
import tripphone.SecretStore
import java.io.File
import java.io.FileOutputStream
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

class KeystoreSecretStore(private val file: File) : SecretStore {
    private val values = LinkedHashMap<String, String>()

    init {
        // A file that cannot be read is an error here, not an empty store: an empty answer would make the device
        // start afresh and leave a stray file in the repository. The caller shows "sync unavailable" and logging goes on.
        if (file.exists()) {
            val raw = file.readBytes()
            require(raw.size > IV_BYTES + 16) { "the sync store is damaged" }
            val c = Cipher.getInstance(MODE).apply { init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, raw, 0, IV_BYTES)) }
            val json = JSONObject(String(c.doFinal(raw, IV_BYTES, raw.size - IV_BYTES), Charsets.UTF_8))
            json.keys().forEach { values[it] = json.getString(it) }
        }
    }

    @Synchronized override fun get(key: String): String = values[key] ?: ""

    @Synchronized override fun set(key: String, value: String) { values[key] = value; save() }

    @Synchronized override fun remove(key: String) { values.remove(key); save() }

    /** Writes a temporary file and renames it over the real one, so a crash leaves the old file or the new one. */
    private fun save() {
        val c = Cipher.getInstance(MODE).apply { init(Cipher.ENCRYPT_MODE, key()) } // the Keystore makes a fresh IV every time
        val body = c.doFinal(JSONObject(values as Map<*, *>).toString().toByteArray(Charsets.UTF_8))
        val tmp = File(file.path + ".tmp")
        FileOutputStream(tmp).use { it.write(c.iv); it.write(body); it.fd.sync() }
        check(tmp.renameTo(file)) { "could not replace the sync store" }
    }

    private fun key(): SecretKey {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (ks.getKey(ALIAS, null) as? SecretKey)?.let { return it }
        check(!file.exists()) { "the sync store exists but its key is gone (the phone's lock or keys were reset)" }
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").apply {
            init(KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).setKeySize(256).build())
        }.generateKey()
    }

    companion object {
        private const val ALIAS = "triplog-sync-store"
        private const val MODE = "AES/GCM/NoPadding"
        private const val IV_BYTES = 12
    }
}
