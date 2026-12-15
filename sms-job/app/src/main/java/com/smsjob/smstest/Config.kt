package com.smsjob.smstest

import android.content.Context
import java.util.UUID

/**
 * What the app remembers about its server: the address, this phone's
 * device_key (its identity, created once), and the token handed out after an
 * admin approves the phone. See docs/设备通信协议.md in the server repo.
 */
object Config {

    private fun prefs(ctx: Context) = ctx.getSharedPreferences("agent", Context.MODE_PRIVATE)

    /** Server base URL without a trailing slash. */
    fun serverUrl(ctx: Context): String =
        (prefs(ctx).getString("server", null)?.takeIf { it.isNotBlank() } ?: BuildConfig.SERVER_URL).trimEnd('/')

    fun isDefaultServer(ctx: Context) = prefs(ctx).getString("server", null).isNullOrBlank()

    /** Points the app at another server (null = the built-in one). The old token belongs to the old server. */
    fun setServerUrl(ctx: Context, url: String?) {
        prefs(ctx).edit().putString("server", url?.trim()?.trimEnd('/')).commit()
        clearToken(ctx)
    }

    fun wsUrl(ctx: Context): String = serverUrl(ctx).replaceFirst(Regex("^http"), "ws") + "/ws/device"

    /** This phone's identity for enrolling. Kept for good; losing it makes the phone a new device. */
    fun deviceKey(ctx: Context): String {
        prefs(ctx).getString("device_key", null)?.let { return it }
        val key = UUID.randomUUID().toString()
        prefs(ctx).edit().putString("device_key", key).commit()
        return key
    }

    /** After a rejection the phone applies again as a new request. */
    fun resetDeviceKey(ctx: Context) {
        prefs(ctx).edit().remove("device_key").commit()
        clearToken(ctx)
    }

    fun token(ctx: Context): String? = prefs(ctx).getString("token", null)
    fun deviceName(ctx: Context): String = prefs(ctx).getString("device_name", "").orEmpty()

    fun saveToken(ctx: Context, token: String, name: String) {
        prefs(ctx).edit().putString("token", token).putString("device_name", name).commit()
    }

    fun clearToken(ctx: Context) {
        prefs(ctx).edit().remove("token").remove("device_name").commit()
    }
}
