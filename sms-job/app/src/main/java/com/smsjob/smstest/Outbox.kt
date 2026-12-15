package com.smsjob.smstest

import android.content.Context
import org.json.JSONObject

/**
 * Results not yet confirmed by the server (no result_ack). Kept on disk so a
 * result survives a dropped connection or a restarted app and is sent again
 * after reconnecting; the server handles repeats safely. Main thread only.
 */
object Outbox {

    class Item(val taskId: Long, val success: Boolean, val error: String)

    private const val PREFS = "outbox"

    private fun prefs(ctx: Context) = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    fun add(ctx: Context, taskId: Long, success: Boolean, error: String) {
        val v = JSONObject().put("success", success).put("error", error).toString()
        prefs(ctx).edit().putString(taskId.toString(), v).commit()
    }

    fun remove(ctx: Context, taskId: Long) {
        prefs(ctx).edit().remove(taskId.toString()).commit()
    }

    fun all(ctx: Context): List<Item> = prefs(ctx).all.mapNotNull { (k, v) ->
        runCatching {
            val o = JSONObject(v as String)
            Item(k.toLong(), o.getBoolean("success"), o.optString("error"))
        }.getOrNull()
    }
}
