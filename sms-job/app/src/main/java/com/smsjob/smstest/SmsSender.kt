package com.smsjob.smstest

import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.telephony.SmsManager

object SmsSender {

    /**
     * 用指定 SIM 卡发送短信，结果通过 [SmsResultReceiver] 异步写回 [RecordStore]。
     * [taskId] 不为 0 时，各段结果回来后由 [TaskResults] 回报给服务端。
     */
    fun send(ctx: Context, subId: Int, simLabel: String, to: String, text: String, mode: String, taskId: Long = 0): SendRecord {
        val app = ctx.applicationContext
        val sms = smsManagerFor(app, subId)
        val parts = sms.divideMessage(text)
        val record = SendRecord(
            id = RecordStore.newId(),
            time = System.currentTimeMillis(),
            sim = simLabel,
            to = to,
            parts = parts.size,
            mode = mode,
            envAtSend = DeviceStatus.snapshot(app),
            taskId = taskId,
        )
        RecordStore.add(app, record)

        try {
            val sent = ArrayList(parts.indices.map { resultIntent(app, SmsResultReceiver.ACTION_SENT, record.id, it) })
            val delivered = ArrayList(parts.indices.map { resultIntent(app, SmsResultReceiver.ACTION_DELIVERED, record.id, it) })
            if (parts.size == 1) {
                sms.sendTextMessage(to, null, parts[0], sent[0], delivered[0])
            } else {
                sms.sendMultipartTextMessage(to, null, parts, sent, delivered)
            }
        } catch (e: Exception) {
            RecordStore.update(app, record.id) { it.sentError = "${e.javaClass.simpleName}: ${e.message}" }
        }
        return record
    }

    private fun smsManagerFor(ctx: Context, subId: Int): SmsManager =
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            ctx.getSystemService(SmsManager::class.java).createForSubscriptionId(subId)
        } else {
            @Suppress("DEPRECATION")
            SmsManager.getSmsManagerForSubscriptionId(subId)
        }

    private fun resultIntent(ctx: Context, action: String, recordId: Long, part: Int): PendingIntent {
        val intent = Intent(ctx, SmsResultReceiver::class.java)
            .setAction(action)
            // data 不同才能让每段的 PendingIntent 互相独立
            .setData(Uri.parse("smstest://$action/$recordId/$part"))
            .putExtra(SmsResultReceiver.EXTRA_ID, recordId)
            .putExtra(SmsResultReceiver.EXTRA_PART, part)
        // MUTABLE：系统会往 Intent 里补充 errorCode / pdu 等信息
        return PendingIntent.getBroadcast(ctx, 0, intent, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_MUTABLE)
    }

    fun describeSentCode(code: Int): String = when (code) {
        -1 -> "成功"
        1 -> "通用失败（可能是被系统/安全中心拦截或用户拒绝）"
        2 -> "无线电已关闭（飞行模式？）"
        3 -> "PDU 为空"
        4 -> "无服务（无信号或 SIM 未注册网络）"
        5 -> "发送频率超限"
        6 -> "FDN 固定拨号限制"
        7 -> "短号码需要用户确认"
        8 -> "短号码被禁止发送"
        9 -> "无线模块不可用"
        10 -> "网络拒绝"
        11 -> "参数无效"
        12 -> "状态无效"
        13 -> "内存不足"
        14 -> "短信格式无效"
        15 -> "系统错误"
        16 -> "基带（Modem）错误"
        17 -> "网络错误"
        18 -> "编码错误"
        19 -> "短信中心号码无效"
        20 -> "操作不被允许"
        21 -> "内部错误"
        22 -> "资源不足"
        23 -> "已取消"
        24 -> "请求不被支持"
        else -> "错误码 $code"
    }

    /** 回报给服务端的失败原因：简短、固定，后台按它统计。 */
    fun shortError(code: Int): String = when (code) {
        1 -> "系统拦截"
        2 -> "飞行模式"
        4 -> "无信号"
        5 -> "发送频率超限"
        6 -> "固定拨号限制"
        10, 17 -> "网络拒绝"
        19 -> "短信中心号码无效"
        else -> "发送失败(错误码 $code)"
    }

    /** TP-Status：0 为成功送达，0x20~0x3F 为临时失败（运营商仍在重试），0x40 起为永久失败。 */
    fun describeDeliveryStatus(status: Int): String = when {
        status == 0 -> "对方已收到"
        status < 0 -> "回执无法解析"
        status in 0x20..0x3F -> "暂未送达，运营商重试中（状态 0x%02X）".format(status)
        status >= 0x40 -> "送达失败（状态 0x%02X）".format(status)
        else -> "回执状态 0x%02X".format(status)
    }
}
