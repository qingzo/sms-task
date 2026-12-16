package com.smsjob.smstest

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.os.SystemClock
import android.provider.Settings

/**
 * Android's own checks on outgoing SMS, both of which stop unattended sending
 * with a dialog nobody is there to answer:
 *  - more than 30 messages in 30 minutes from one app;
 *  - every message to a short code such as 96831 ("may cost money").
 *
 * Both are global settings that need WRITE_SECURE_SETTINGS, which an ordinary
 * app cannot request; it is granted once with adb (see [GRANT_COMMAND]). With
 * it the app lifts the checks itself every time the service starts.
 *
 * The rate limit is read when the phone process starts, so it takes effect
 * after the next reboot; the short code switch takes effect at once.
 */
object SmsLimits {

    const val GRANT_COMMAND =
        "adb shell pm grant ${BuildConfig.APPLICATION_ID} android.permission.WRITE_SECURE_SETTINGS"

    private const val MAX_COUNT = "sms_outgoing_check_max_count"
    private const val CHECK_INTERVAL = "sms_outgoing_check_interval_ms"
    private const val SHORT_CODE_CONFIRMATION = "sms_short_code_confirmation"

    private const val PREFS = "sms_limits"
    private const val KEY_APPLIED_AT = "applied_at"

    enum class State {
        /** WRITE_SECURE_SETTINGS has not been granted */
        NO_PERMISSION,
        /** Lifted, but the phone has not rebooted since, so the rate limit still holds */
        NEEDS_REBOOT,
        LIFTED,
        /** Granted, yet the system refused the write */
        FAILED,
    }

    fun canWrite(ctx: Context) =
        ctx.checkSelfPermission(Manifest.permission.WRITE_SECURE_SETTINGS) == PackageManager.PERMISSION_GRANTED

    /** Lifts both checks if allowed. Safe to call any time; writing the same values again changes nothing. */
    fun apply(ctx: Context): State {
        if (!canWrite(ctx)) return State.NO_PERMISSION
        val cr = ctx.contentResolver
        val ok = runCatching {
            Settings.Global.putInt(cr, MAX_COUNT, 100_000) and
                Settings.Global.putInt(cr, CHECK_INTERVAL, 60_000) and
                Settings.Global.putInt(cr, SHORT_CODE_CONFIRMATION, 0)
        }.getOrDefault(false)
        if (!ok) return State.FAILED
        val prefs = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        if (!prefs.contains(KEY_APPLIED_AT)) prefs.edit().putLong(KEY_APPLIED_AT, System.currentTimeMillis()).apply()
        return state(ctx)
    }

    private fun state(ctx: Context): State {
        if (!canWrite(ctx)) return State.NO_PERMISSION
        val appliedAt = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getLong(KEY_APPLIED_AT, 0)
        if (appliedAt == 0L) return State.FAILED
        val bootedAt = System.currentTimeMillis() - SystemClock.elapsedRealtime()
        return if (bootedAt < appliedAt) State.NEEDS_REBOOT else State.LIFTED
    }
}
