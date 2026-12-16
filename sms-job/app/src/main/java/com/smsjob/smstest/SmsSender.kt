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
        5 -> "发送频率超限（系统「大量短信」弹窗被拒绝）"
        6 -> "FDN 固定拨号限制"
        7 -> "短号码发送被拒绝（付费短信弹窗点了不允许）"
        8 -> "短号码被禁止发送（付费短信权限为「永不允许」）"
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
        29 -> "紧急呼叫期间禁止发短信"
        30 -> "系统重试后仍失败"
        31 -> "系统服务异常"
        // 100 起是基带（RIL）返回的错误
        100 -> "基带：无线模块不可用"
        101 -> "基带：发送失败，可重试"
        102 -> "基带：网络拒绝"
        103 -> "基带：状态无效"
        104 -> "基带：参数无效"
        105 -> "基带：内存不足"
        106 -> "基带：发送频率超限"
        107 -> "基带：短信格式无效"
        108 -> "基带：系统错误"
        109 -> "基带：编码错误"
        110 -> "基带：短信中心号码无效"
        111 -> "基带：Modem 错误"
        112 -> "基带：网络错误（卡未注册网络或信号太差？）"
        113 -> "基带：内部错误"
        114 -> "基带：请求不被支持"
        115 -> "基带：Modem 状态无效"
        116 -> "基带：网络未就绪（卡还没注册上网络）"
        117 -> "基带：操作不被允许"
        118 -> "基带：资源不足"
        119 -> "基带：已取消"
        120 -> "基带：SIM 卡不存在"
        121 -> "基带：通话中不能发短信"
        122 -> "基带：网络禁止接入"
        123 -> "基带：被通话阻断"
        else -> "错误码 $code"
    }

    /** 回报给服务端的失败原因：简短、固定，后台按它统计。 */
    fun shortError(code: Int): String = when (code) {
        1 -> "系统拦截"
        2 -> "飞行模式"
        4, 116 -> "无信号"
        5, 106 -> "发送频率超限"
        6 -> "固定拨号限制"
        7, 8 -> "短号码未获允许"
        10, 17, 102, 112, 122 -> "网络拒绝"
        19, 110 -> "短信中心号码无效"
        120 -> "SIM 卡异常"
        else -> "发送失败(错误码 $code)"
    }

    /** 没有 + 号、不超过 8 位的号码，如 96831。系统对这类号码有付费短信确认。 */
    fun isShortCode(to: String): Boolean = !to.startsWith("+") && to.length <= 8

    /** TP-Status：0 为成功送达，0x20~0x3F 为临时失败（运营商仍在重试），0x40 起为永久失败。 */
    fun describeDeliveryStatus(status: Int): String = when {
        status == 0 -> "对方已收到"
        status < 0 -> "回执无法解析"
        status in 0x20..0x3F -> "暂未送达，运营商重试中（状态 0x%02X）".format(status)
        status >= 0x40 -> "送达失败（状态 0x%02X）".format(status)
        else -> "回执状态 0x%02X".format(status)
    }
}
