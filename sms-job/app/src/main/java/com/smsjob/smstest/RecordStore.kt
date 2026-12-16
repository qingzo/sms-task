package com.smsjob.smstest

import android.content.Context
import org.json.JSONArray
import org.json.JSONObject

/** 一条发送记录。多段短信每段各有一个发送结果和回执结果。 */
class SendRecord(
    val id: Long,
    val time: Long,
    val sim: String,
    val to: String,
    val parts: Int,
    val mode: String,
    val envAtSend: String,
    /** 服务端任务 ID；手动测试发送为 0 */
    val taskId: Long = 0,
) {
    /** 段序号 -> sentIntent 的 resultCode */
    val sentResults = mutableMapOf<Int, Int>()
    /** 段序号 -> 回执中的 TP-Status */
    val deliveryResults = mutableMapOf<Int, Int>()
    /** 调用发送接口时直接抛出的异常（例如没有权限） */
    var sentError: String? = null
    /** 结果已交给服务端回报队列，不再重复回报 */
    var reported = false

    /**
     * 回报给服务端的结果：(是否成功, 失败原因)；各段结果还没回来时为 null。
     * 失败原因用简短的固定写法，后台按它统计失败原因。
     */
    fun outcome(): Pair<Boolean, String>? {
        sentError?.let { return false to if (it.startsWith("SecurityException")) "无发送权限" else "发送失败" }
        if (sentResults.size < parts) return null
        val failed = sentResults.values.firstOrNull { it != -1 } ?: return true to ""
        return false to SmsSender.shortError(failed)
    }

    fun sentSummary(): String {
        sentError?.let { return "❌ 调用失败：$it" }
        if (sentResults.size < parts) {
            return "⏳ 等待系统返回结果（${sentResults.size}/$parts）" +
                if (SmsSender.isShortCode(to)) "\n   发往短号码：一直等待通常是系统在弹窗请求确认，见上方「短信系统限制」" else ""
        }
        val failed = sentResults.entries.firstOrNull { it.value != -1 }
            ?: return "✅ 发送成功（已提交运营商）"
        val prefix = if (parts > 1) "第 ${failed.key + 1} 段：" else ""
        return "❌ $prefix${SmsSender.describeSentCode(failed.value)}"
    }

    fun deliverySummary(): String {
        if (sentError != null) return "-"
        if (deliveryResults.isEmpty()) return "⏳ 暂无回执（运营商不一定返回，仅作参考）"
        val bad = deliveryResults.entries.firstOrNull { it.value != 0 }
            ?: return if (deliveryResults.size < parts) "⏳ 已收到 ${deliveryResults.size}/$parts 段回执" else "✅ 对方已收到"
        return "⚠️ ${SmsSender.describeDeliveryStatus(bad.value)}"
    }

    fun toJson(): JSONObject = JSONObject().apply {
        put("id", id); put("time", time); put("sim", sim); put("to", to)
        put("parts", parts); put("mode", mode); put("env", envAtSend)
        put("taskId", taskId); put("reported", reported)
        put("sentError", sentError)
        put("sent", JSONObject(sentResults.mapKeys { it.key.toString() }))
        put("delivery", JSONObject(deliveryResults.mapKeys { it.key.toString() }))
    }

    companion object {
        fun fromJson(o: JSONObject) = SendRecord(
            o.getLong("id"), o.getLong("time"), o.getString("sim"), o.getString("to"),
            o.getInt("parts"), o.getString("mode"), o.getString("env"), o.optLong("taskId"),
        ).apply {
            reported = o.optBoolean("reported")
            sentError = o.optString("sentError").takeIf { it.isNotEmpty() && it != "null" }
            o.optJSONObject("sent")?.let { s -> s.keys().forEach { sentResults[it.toInt()] = s.getInt(it) } }
            o.optJSONObject("delivery")?.let { d -> d.keys().forEach { deliveryResults[it.toInt()] = d.getInt(it) } }
        }
    }
}

/** 发送记录存储：内存 + SharedPreferences，App 被杀后记录还在。所有调用都在主线程。 */
object RecordStore {
    private const val PREFS = "records"
    private const val KEY = "list"
    private const val MAX = 200

    private var records: MutableList<SendRecord>? = null
    private var lastId = 0L
    private val listeners = mutableSetOf<() -> Unit>()

    fun addListener(l: () -> Unit) { listeners += l }
    fun removeListener(l: () -> Unit) { listeners -= l }

    fun all(ctx: Context): List<SendRecord> = load(ctx).sortedByDescending { it.id }

    fun get(ctx: Context, id: Long): SendRecord? = load(ctx).firstOrNull { it.id == id }

    fun newId(): Long {
        lastId = maxOf(System.currentTimeMillis(), lastId + 1)
        return lastId
    }

    fun add(ctx: Context, r: SendRecord) {
        val list = load(ctx)
        list += r
        while (list.size > MAX) list.removeAt(0)
        save(ctx)
    }

    fun update(ctx: Context, id: Long, block: (SendRecord) -> Unit) {
        load(ctx).firstOrNull { it.id == id }?.let { block(it); save(ctx) }
    }

    fun clear(ctx: Context) {
        load(ctx).clear()
        save(ctx)
    }

    private fun load(ctx: Context): MutableList<SendRecord> {
        records?.let { return it }
        val raw = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getString(KEY, "[]")
        val arr = runCatching { JSONArray(raw) }.getOrDefault(JSONArray())
        val list = (0 until arr.length()).mapNotNull { runCatching { SendRecord.fromJson(arr.getJSONObject(it)) }.getOrNull() }
        return list.toMutableList().also { records = it }
    }

    private fun save(ctx: Context) {
        val arr = JSONArray()
        load(ctx).forEach { arr.put(it.toJson()) }
        ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putString(KEY, arr.toString()).apply()
        listeners.toList().forEach { it() }
    }
}
