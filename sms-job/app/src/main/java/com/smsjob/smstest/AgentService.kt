package com.smsjob.smstest

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.net.wifi.WifiManager
import android.os.BatteryManager
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager
import android.telephony.PhoneStateListener
import android.telephony.ServiceState
import android.telephony.SubscriptionManager
import android.telephony.TelephonyCallback
import android.telephony.TelephonyManager
import android.util.Log
import com.smsjob.smstest.AgentState.Phase
import okhttp3.Call
import okhttp3.Callback
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import org.json.JSONObject
import java.io.IOException
import java.util.concurrent.TimeUnit

/**
 * Keeps this phone connected to the AntCode server and sends the SMS it is given.
 *
 * Without a token it polls the enroll endpoint and shows the pair code until an
 * admin approves the phone; with a token it holds the WebSocket open, reports
 * its SIM cards, heartbeats, and runs tasks: ack → wait for ok → send with the
 * assigned card → report the result. The protocol is docs/设备通信协议.md in the
 * server repo. Everything runs on the main thread; network callbacks are posted
 * back to it.
 */
class AgentService : Service() {

    private val main = Handler(Looper.getMainLooper())
    private val http = OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(20, TimeUnit.SECONDS)
        .writeTimeout(20, TimeUnit.SECONDS)
        .build()
    // The server pings every 30s and OkHttp answers by itself; reads never time out.
    private val wsClient = http.newBuilder().readTimeout(0, TimeUnit.MILLISECONDS).build()

    private var running = false
    private var ws: WebSocket? = null
    /** Bumped whenever the connection is replaced; callbacks from an older one are ignored. */
    private var generation = 0
    private var retryIndex = 0
    private var unansweredHeartbeats = 0
    /** Tasks acked and waiting for ack_result, by task id */
    private val awaitingAck = mutableMapOf<Long, JSONObject>()
    /** The next scheduled enroll poll or reconnect */
    private var nextStep: Runnable? = null

    private var wakeLock: PowerManager.WakeLock? = null
    private var wifiLock: WifiManager.WifiLock? = null
    private var simListener: SubscriptionManager.OnSubscriptionsChangedListener? = null
    /** Unregisters the per-card service state listeners from [watchService] */
    private val serviceUnwatchers = mutableListOf<() -> Unit>()
    /** in_service per slot as last reported, so only real changes trigger a report */
    private var lastService: Map<Int, Boolean?> = emptyMap()
    private val stateListener: () -> Unit = { updateNotification() }

    private val heartbeat = object : Runnable {
        override fun run() {
            val socket = ws ?: return
            if (unansweredHeartbeats >= 2) {
                // Two heartbeats without a reply: the link is dead even if TCP has not noticed.
                socket.cancel()
                return
            }
            unansweredHeartbeats++
            send(JSONObject().put("type", "heartbeat").put("data", heartbeatData()))
            main.postDelayed(this, HEARTBEAT_MS)
        }
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        instance = this
        showForeground()
        acquireLocks()
        SmsLimits.apply(this)
        AgentState.addListener(stateListener)
        watchSims()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        showForeground()
        if (!running || intent?.action == ACTION_RESTART) {
            running = true
            restart()
        }
        return START_STICKY
    }

    override fun onDestroy() {
        instance = null
        generation++
        ws?.cancel()
        main.removeCallbacksAndMessages(null)
        AgentState.removeListener(stateListener)
        simListener?.let { l -> runCatching { getSystemService(SubscriptionManager::class.java)?.removeOnSubscriptionsChangedListener(l) } }
        unwatchService()
        wakeLock?.takeIf { it.isHeld }?.release()
        wifiLock?.takeIf { it.isHeld }?.release()
        super.onDestroy()
    }

    /** Drops whatever is in progress and starts over: enroll without a token, connect with one. */
    private fun restart() {
        generation++
        ws?.cancel()
        ws = null
        main.removeCallbacks(heartbeat)
        cancelNextStep()
        awaitingAck.clear()
        retryIndex = 0
        watchService() // also after permissions were granted, which ends in a restart
        if (Config.token(this) == null) enroll() else connect()
    }

    private fun later(delayMs: Long, step: () -> Unit) {
        cancelNextStep()
        nextStep = Runnable { nextStep = null; step() }.also { main.postDelayed(it, delayMs) }
    }

    private fun cancelNextStep() {
        nextStep?.let { main.removeCallbacks(it) }
        nextStep = null
    }

    // ---------- enroll (protocol section 2) ----------

    private fun enroll() {
        if (AgentState.phase != Phase.ENROLLING) AgentState.set(Phase.ENROLLING)
        val body = JSONObject()
            .put("device_key", Config.deviceKey(this))
            .put("model", "${Build.MANUFACTURER} ${Build.MODEL}".trim())
            .put("app_version", BuildConfig.VERSION_NAME)
        val req = Request.Builder()
            .url(Config.serverUrl(this) + "/api/device/enroll")
            .post(body.toString().toRequestBody(JSON_TYPE))
            .build()
        val gen = generation
        http.newCall(req).enqueue(object : Callback {
            override fun onFailure(call: Call, e: IOException) {
                main.post { if (gen == generation) enrollFailed("连不上服务器：${describe(e)}") }
            }

            override fun onResponse(call: Call, response: Response) {
                val status = response.code
                val text = response.use { it.body?.string().orEmpty() }
                main.post { if (gen == generation) onEnrollReply(status, text) }
            }
        })
    }

    private fun describe(e: Throwable): String = when (e) {
        is javax.net.ssl.SSLException, is java.security.cert.CertificateException ->
            "HTTPS 证书无效（服务器还没配置好证书？）"
        is java.net.UnknownHostException -> "找不到服务器（域名解析失败）"
        is java.net.SocketTimeoutException -> "连接超时"
        is java.net.ConnectException -> "服务器拒绝连接（服务没启动或端口没开放）"
        else -> e.message ?: e.javaClass.simpleName
    }

    private fun enrollFailed(reason: String, retryMs: Long = 5_000) {
        AgentState.set(Phase.ENROLLING, reason, AgentState.pairCode)
        later(retryMs) { enroll() }
    }

    private fun onEnrollReply(status: Int, text: String) {
        val o = runCatching { JSONObject(text) }.getOrNull()
            ?: return enrollFailed("服务器返回了无法识别的内容（HTTP $status），请检查服务器地址")
        val code = o.optInt("code", -1)
        if (code != 0) return enrollFailed(o.optString("msg"), if (code == 429) 30_000 else 10_000)
        val d = o.optJSONObject("data") ?: return enrollFailed("服务器返回了无法识别的内容")
        when (d.optString("status")) {
            "pending" -> {
                AgentState.set(Phase.ENROLLING, "", d.optString("pair_code"))
                later(ENROLL_POLL_MS) { enroll() }
            }
            "approved" -> {
                Config.saveToken(this, d.getString("token"), d.optString("name"))
                connect()
            }
            "rejected" -> AgentState.set(Phase.REJECTED)
            else -> enrollFailed("服务器返回了无法识别的内容")
        }
    }

    // ---------- connection (sections 3 and 6) ----------

    private fun connect() {
        val token = Config.token(this) ?: return enroll()
        if (AgentState.phase != Phase.RETRYING) AgentState.set(Phase.CONNECTING)
        val gen = ++generation
        val req = Request.Builder()
            .url(Config.wsUrl(this))
            .header("Authorization", "Bearer $token")
            .build()
        ws = wsClient.newWebSocket(req, object : WebSocketListener() {
            override fun onMessage(webSocket: WebSocket, text: String) {
                main.post { if (gen == generation) onMessage(text) }
            }

            override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                webSocket.close(1000, null)
            }

            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                main.post { if (gen == generation) dropped("服务器关闭了连接") }
            }

            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                val status = response?.code
                main.post {
                    if (gen != generation) return@post
                    if (status == 401) unauthorized()
                    else dropped(if (status != null) "服务器返回 HTTP $status" else "网络错误：${describe(t)}")
                }
            }
        })
    }

    private fun dropped(reason: String) {
        ws = null
        main.removeCallbacks(heartbeat)
        // The server hands tasks this phone has not confirmed to another card.
        awaitingAck.clear()
        val delay = RETRY_DELAYS_MS[minOf(retryIndex, RETRY_DELAYS_MS.size - 1)]
        retryIndex++
        AgentState.set(Phase.RETRYING, reason)
        later(delay) { connect() }
    }

    /** The token no longer works: apply again with the same device_key (section 2, 令牌失效时). */
    private fun unauthorized() {
        ws = null
        main.removeCallbacks(heartbeat)
        awaitingAck.clear()
        Config.clearToken(this)
        retryIndex = 0
        enroll()
    }

    private fun send(msg: JSONObject) {
        ws?.send(msg.toString())
    }

    private fun onMessage(text: String) {
        val m = runCatching { JSONObject(text) }.getOrNull() ?: return
        when (m.optString("type")) {
            "welcome" -> onWelcome()
            "heartbeat_ack" -> unansweredHeartbeats = 0
            "task" -> m.optJSONObject("data")?.let { onTask(it) }
            "ack_result" -> onAckResult(m.optLong("task_id"), m.optBoolean("ok"))
            "result_ack" -> Outbox.remove(this, m.optLong("task_id"))
            "error" -> Log.w(TAG, "server says: ${m.optString("error")}")
            // Other types are ignored: the server may add new ones.
        }
    }

    private fun onWelcome() {
        retryIndex = 0
        unansweredHeartbeats = 0
        AgentState.set(Phase.ONLINE)
        reportSims()
        flushOutbox()
        main.removeCallbacks(heartbeat)
        main.postDelayed(heartbeat, HEARTBEAT_MS)
    }

    private fun reportSims() {
        if (ws == null) return
        val sims = SimReader.read(this).sims
        lastService = sims.associate { it.slot to it.inService }
        send(JSONObject().put("type", "sims").put("sims", SimReader.toJson(sims)))
    }

    private fun heartbeatData(): JSONObject {
        val sims = SimReader.read(this).sims
        lastService = sims.associate { it.slot to it.inService }
        return JSONObject()
            .put("app_version", BuildConfig.VERSION_NAME)
            .put("sims", SimReader.toJson(sims))
            .apply {
                batteryLevel()?.let { put("battery", it) }
                sims.mapNotNull { it.signalLevel }.maxOrNull()?.let { put("signal", it) }
            }
    }

    private fun batteryLevel(): Int? {
        val level = getSystemService(BatteryManager::class.java)?.getIntProperty(BatteryManager.BATTERY_PROPERTY_CAPACITY)
        return level?.takeIf { it in 0..100 }
    }

    /** Sends every result the server has not confirmed yet. Safe to call any time. */
    fun flushOutbox() {
        if (ws == null || AgentState.phase != Phase.ONLINE) return
        Outbox.all(this).forEach { r ->
            send(JSONObject().put("type", "result").put("task_id", r.taskId).put("success", r.success).apply {
                if (!r.success) put("error", r.error)
            })
        }
    }

    // ---------- tasks (sections 4.3, 4.4, 5) ----------

    private fun onTask(d: JSONObject) {
        val id = d.optLong("task_id")
        if (id <= 0) return
        awaitingAck[id] = d
        send(JSONObject().put("type", "ack").put("task_id", id))
    }

    private fun onAckResult(taskId: Long, ok: Boolean) {
        val d = awaitingAck.remove(taskId) ?: return
        // ok=false: the ack came too late and the task went elsewhere, or it was cancelled. Never send.
        if (ok) execute(d)
    }

    private fun execute(d: JSONObject) {
        val taskId = d.getLong("task_id")
        val to = d.optString("target_phone").trim()
        val content = d.optString("content")
        val slot = d.optInt("sim_slot", -1)
        if (to.isEmpty() || content.isBlank()) return TaskResults.failBeforeSending(this, taskId, "缺少号码或内容")
        if (checkSelfPermission(Manifest.permission.SEND_SMS) != PackageManager.PERMISSION_GRANTED) {
            return TaskResults.failBeforeSending(this, taskId, "无发送权限")
        }
        val sim = SimReader.read(this).sims.firstOrNull { it.slot == slot }
        if (sim == null) {
            reportSims()
            return TaskResults.failBeforeSending(this, taskId, "SIM 卡异常")
        }
        if (sim.inService == false) {
            // The server learns from this report to stop giving the card tasks.
            reportSims()
            return TaskResults.failBeforeSending(this, taskId, "无信号")
        }
        val record = runCatching {
            SmsSender.send(this, sim.subId, sim.label, to, content, "任务 ${d.optString("task_no")}", taskId)
        }.getOrElse {
            Log.e(TAG, "send failed", it)
            return TaskResults.failBeforeSending(this, taskId, "发送失败")
        }
        TaskResults.check(this, record.id) // a send that threw right away is already complete
        main.postDelayed({ TaskResults.timeout(this, record.id) }, TaskResults.SEND_TIMEOUT_MS)
    }

    // ---------- keeping alive ----------

    private fun acquireLocks() {
        wakeLock = getSystemService(PowerManager::class.java)
            .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "antcode:agent")
            .apply { setReferenceCounted(false); acquire() }
        @Suppress("DEPRECATION")
        wifiLock = (applicationContext.getSystemService(Context.WIFI_SERVICE) as? WifiManager)
            ?.createWifiLock(WifiManager.WIFI_MODE_FULL_HIGH_PERF, "antcode:agent")
            ?.apply { setReferenceCounted(false); acquire() }
    }

    /** Re-reports the cards when one is inserted, removed or swapped. */
    private fun watchSims() {
        val sm = getSystemService(SubscriptionManager::class.java) ?: return
        val l = object : SubscriptionManager.OnSubscriptionsChangedListener() {
            override fun onSubscriptionsChanged() {
                watchService()
                if (AgentState.phase == Phase.ONLINE) reportSims()
            }
        }
        @Suppress("DEPRECATION")
        if (runCatching { sm.addOnSubscriptionsChangedListener(l) }.isSuccess) simListener = l
    }

    /**
     * Reports the cards as soon as one gains or loses network registration,
     * so the server stops giving tasks to a card that just lost service
     * instead of finding out at the next heartbeat.
     */
    private fun watchService() {
        unwatchService()
        val tm = getSystemService(TelephonyManager::class.java) ?: return
        SimReader.read(this).sims.forEach { sim ->
            val subTm = tm.createForSubscriptionId(sim.subId)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                val cb = object : TelephonyCallback(), TelephonyCallback.ServiceStateListener {
                    override fun onServiceStateChanged(serviceState: ServiceState) = onServiceChanged()
                }
                if (runCatching { subTm.registerTelephonyCallback(mainExecutor, cb) }.isSuccess) {
                    serviceUnwatchers += { runCatching { subTm.unregisterTelephonyCallback(cb) } }
                }
            } else {
                @Suppress("DEPRECATION")
                val l = object : PhoneStateListener() {
                    @Deprecated("Deprecated in Java")
                    override fun onServiceStateChanged(serviceState: ServiceState?) = onServiceChanged()
                }
                @Suppress("DEPRECATION")
                if (runCatching { subTm.listen(l, PhoneStateListener.LISTEN_SERVICE_STATE) }.isSuccess) {
                    serviceUnwatchers += { runCatching { subTm.listen(l, PhoneStateListener.LISTEN_NONE) } }
                }
            }
        }
    }

    private fun unwatchService() {
        serviceUnwatchers.forEach { it() }
        serviceUnwatchers.clear()
    }

    /** Service state also changes with the cell or radio type; only a change in registration is worth a report. */
    private fun onServiceChanged() {
        if (AgentState.phase != Phase.ONLINE) return
        val now = SimReader.read(this).sims.associate { it.slot to it.inService }
        if (now != lastService) reportSims()
    }

    private fun buildNotification(): Notification {
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        return Notification.Builder(this, CHANNEL)
            .setSmallIcon(android.R.drawable.stat_notify_chat)
            .setContentTitle("AntCode")
            .setContentText(AgentState.summary(Config.deviceName(this)))
            .setContentIntent(open)
            .setOngoing(true)
            .build()
    }

    private fun showForeground() {
        getSystemService(NotificationManager::class.java)
            .createNotificationChannel(NotificationChannel(CHANNEL, "运行状态", NotificationManager.IMPORTANCE_LOW))
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            startForeground(NOTIFY_ID, buildNotification(), ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        } else {
            startForeground(NOTIFY_ID, buildNotification())
        }
    }

    private fun updateNotification() {
        getSystemService(NotificationManager::class.java).notify(NOTIFY_ID, buildNotification())
    }

    companion object {
        private const val TAG = "AntCode"
        private const val ACTION_RESTART = "com.smsjob.smstest.RESTART"
        private const val CHANNEL = "agent"
        private const val NOTIFY_ID = 1
        private const val HEARTBEAT_MS = 30_000L
        private const val ENROLL_POLL_MS = 3_000L
        /** Reconnect at once, then back off up to 30s (section 6) */
        private val RETRY_DELAYS_MS = longArrayOf(500, 1_000, 2_000, 4_000, 8_000, 16_000, 30_000)
        private val JSON_TYPE = "application/json; charset=utf-8".toMediaType()

        /** The running service, for results that arrive through broadcast receivers */
        var instance: AgentService? = null
            private set

        fun start(ctx: Context) {
            ctx.startForegroundService(Intent(ctx, AgentService::class.java))
        }

        /** Starts over, e.g. after the server address changed or to apply again. */
        fun restart(ctx: Context) {
            ctx.startForegroundService(Intent(ctx, AgentService::class.java).setAction(ACTION_RESTART))
        }
    }
}
