package com.smsjob.smstest

import android.content.Context

/**
 * Turns the system's per-part send results into one result per task and
 * queues it for the server. Each task is reported once. Main thread only.
 */
object TaskResults {

    /** How long to wait for the system to say whether the SMS went out. */
    const val SEND_TIMEOUT_MS = 120_000L

    /** Called whenever a task's send record changes; reports once every part is in. */
    fun check(ctx: Context, recordId: Long) {
        val r = RecordStore.get(ctx, recordId) ?: return
        if (r.taskId <= 0 || r.reported) return
        val (ok, error) = r.outcome() ?: return
        report(ctx, r, ok, error)
    }

    /**
     * The system never answered. Reporting failure lets the server retry on
     * another card; in the rare case the SMS did go out, the recipient gets two.
     * To a short code this almost always means the system is still waiting
     * for someone to confirm its premium SMS dialog.
     */
    fun timeout(ctx: Context, recordId: Long) {
        val r = RecordStore.get(ctx, recordId) ?: return
        if (r.taskId <= 0 || r.reported) return
        report(ctx, r, false, if (SmsSender.isShortCode(r.to)) "短号码未获允许" else "系统未返回结果")
    }

    /** A task refused before sending (no number, card missing, no permission). */
    fun failBeforeSending(ctx: Context, taskId: Long, error: String) {
        Outbox.add(ctx, taskId, false, error)
        AgentService.instance?.flushOutbox()
    }

    private fun report(ctx: Context, r: SendRecord, ok: Boolean, error: String) {
        RecordStore.update(ctx, r.id) { it.reported = true }
        Outbox.add(ctx, r.taskId, ok, error)
        AgentService.instance?.flushOutbox()
    }
}
