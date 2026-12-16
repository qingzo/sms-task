package com.smsjob.smstest

import android.annotation.SuppressLint
import android.content.Context
import android.os.Build
import android.telephony.AccessNetworkConstants
import android.telephony.NetworkRegistrationInfo
import android.telephony.ServiceState
import android.telephony.SubscriptionManager
import android.telephony.TelephonyManager
import org.json.JSONArray
import org.json.JSONObject

class SimInfo(
    val subId: Int,
    val slot: Int,
    val carrier: String,
    /** 读不到时为 null，很多国内 SIM 卡没有写入本机号码 */
    val number: String?,
    val network: String,
    /** 0–4, null when unknown */
    val signalLevel: Int?,
    /** false: not registered on any network (e.g. "Emergency calls only"), cannot send; null when unknown */
    val inService: Boolean?,
    /**
     * Identifies the card for swap detection. Ordinary apps cannot read the
     * real ICCID on Android 10+, so it falls back to "sub:<subId>": the system
     * gives a new card a new subId, while the same card keeps its subId.
     */
    val iccid: String,
) {
    val signal: String get() = signalLevel?.let { "$it/4" } ?: "未知"
    val service: String get() = when (inService) {
        true -> "正常"
        false -> "无服务（未注册到网络，不能发短信）"
        null -> "未知"
    }
    val label: String get() = "卡${slot + 1} $carrier ${number ?: "(号码未读取到)"}"
}

class SimReport(val sims: List<SimInfo>, val emptySlots: List<String>, val error: String?)

object SimReader {

    @SuppressLint("MissingPermission")
    fun read(ctx: Context): SimReport {
        val sm = ctx.getSystemService(SubscriptionManager::class.java)
        val tm = ctx.getSystemService(TelephonyManager::class.java)
        if (sm == null || tm == null) return SimReport(emptyList(), emptyList(), "这台设备不支持电话功能")
        val subs = try {
            sm.activeSubscriptionInfoList.orEmpty()
        } catch (e: SecurityException) {
            return SimReport(emptyList(), emptyList(), "没有「电话」权限，无法读取 SIM 卡信息")
        }

        val sims = subs.sortedBy { it.simSlotIndex }.map { info ->
            val subTm = tm.createForSubscriptionId(info.subscriptionId)
            SimInfo(
                subId = info.subscriptionId,
                slot = info.simSlotIndex,
                carrier = info.carrierName?.toString().orEmpty().ifEmpty { info.displayName?.toString().orEmpty() },
                number = readNumber(sm, subTm, info.subscriptionId, info),
                network = runCatching { networkName(subTm.dataNetworkType) }.getOrDefault("未知"),
                signalLevel = signalLevel(subTm),
                inService = inService(subTm),
                iccid = runCatching { info.iccId }.getOrNull()?.takeIf { it.isNotBlank() } ?: "sub:${info.subscriptionId}",
            )
        }

        @Suppress("DEPRECATION")
        val slotCount = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) tm.activeModemCount else tm.phoneCount
        val usedSlots = sims.map { it.slot }.toSet()
        val emptySlots = (0 until slotCount).filter { it !in usedSlots }.map { "卡${it + 1}：${simStateName(tm.getSimState(it))}" }
        return SimReport(sims, emptySlots, null)
    }

    /** The `sims` array of the protocol (section 4.1). */
    fun toJson(sims: List<SimInfo>): JSONArray = JSONArray().apply {
        sims.filter { it.slot in 0..7 }.forEach { s ->
            put(JSONObject().put("slot", s.slot).put("phone", s.number.orEmpty())
                .put("iccid", s.iccid).put("carrier", s.carrier)
                .apply { s.inService?.let { put("in_service", it) } })
        }
    }

    /** 依次尝试三种接口，返回第一个非空结果。 */
    @SuppressLint("MissingPermission")
    @Suppress("DEPRECATION")
    private fun readNumber(
        sm: SubscriptionManager,
        tm: TelephonyManager,
        subId: Int,
        info: android.telephony.SubscriptionInfo,
    ): String? {
        val candidates = sequence {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                yield(runCatching { sm.getPhoneNumber(subId) }.getOrNull())
            }
            yield(runCatching { info.number }.getOrNull())
            yield(runCatching { tm.line1Number }.getOrNull())
        }
        return candidates.firstOrNull { !it.isNullOrBlank() }
    }

    private fun signalLevel(tm: TelephonyManager): Int? {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.P) return null
        return runCatching { tm.signalStrength?.level }.getOrNull()
    }

    /**
     * Voice registration alone is not enough: with LTE but no VoLTE the voice
     * state can be out of service while SMS still goes over the data network.
     * A card registered for neither cannot send. The network type is no help
     * here: a card that is only allowed emergency calls still reports the
     * type of the cell it is camped on.
     *
     * Wi-Fi registration (IWLAN) is deliberately not counted: it only says the
     * phone reached the carrier over Wi-Fi, which a roaming card with no
     * cellular service can also do, and whether Wi-Fi calling can actually
     * carry SMS is not visible to ordinary apps. A card that only works over
     * Wi-Fi calling is therefore reported as out of service.
     */
    @SuppressLint("MissingPermission")
    private fun inService(tm: TelephonyManager): Boolean? {
        val ss = runCatching { tm.serviceState }.getOrNull() ?: return null
        if (ss.state == ServiceState.STATE_IN_SERVICE) return true
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R) return false
        return ss.networkRegistrationInfoList.any {
            it.domain and NetworkRegistrationInfo.DOMAIN_PS != 0 &&
                it.transportType == AccessNetworkConstants.TRANSPORT_TYPE_WWAN &&
                it.isRegistered
        }
    }

    private fun networkName(type: Int): String = when (type) {
        TelephonyManager.NETWORK_TYPE_NR -> "5G"
        TelephonyManager.NETWORK_TYPE_LTE, TelephonyManager.NETWORK_TYPE_IWLAN -> "4G"
        TelephonyManager.NETWORK_TYPE_UMTS, TelephonyManager.NETWORK_TYPE_HSDPA, TelephonyManager.NETWORK_TYPE_HSUPA,
        TelephonyManager.NETWORK_TYPE_HSPA, TelephonyManager.NETWORK_TYPE_HSPAP, TelephonyManager.NETWORK_TYPE_EVDO_0,
        TelephonyManager.NETWORK_TYPE_EVDO_A, TelephonyManager.NETWORK_TYPE_EVDO_B, TelephonyManager.NETWORK_TYPE_TD_SCDMA -> "3G"
        TelephonyManager.NETWORK_TYPE_GSM, TelephonyManager.NETWORK_TYPE_GPRS, TelephonyManager.NETWORK_TYPE_EDGE,
        TelephonyManager.NETWORK_TYPE_CDMA, TelephonyManager.NETWORK_TYPE_1xRTT -> "2G"
        TelephonyManager.NETWORK_TYPE_UNKNOWN -> "未连接数据网络"
        else -> "类型 $type"
    }

    private fun simStateName(state: Int): String = when (state) {
        TelephonyManager.SIM_STATE_ABSENT -> "无卡"
        TelephonyManager.SIM_STATE_PIN_REQUIRED -> "需要 PIN 码"
        TelephonyManager.SIM_STATE_PUK_REQUIRED -> "需要 PUK 码"
        TelephonyManager.SIM_STATE_NETWORK_LOCKED -> "网络锁定"
        TelephonyManager.SIM_STATE_READY -> "就绪（但未激活）"
        TelephonyManager.SIM_STATE_NOT_READY -> "未就绪"
        TelephonyManager.SIM_STATE_PERM_DISABLED -> "已永久禁用"
        TelephonyManager.SIM_STATE_CARD_IO_ERROR -> "卡读写错误"
        TelephonyManager.SIM_STATE_CARD_RESTRICTED -> "卡受限"
        else -> "未知状态"
    }
}
