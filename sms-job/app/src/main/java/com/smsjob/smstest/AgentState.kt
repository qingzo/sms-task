package com.smsjob.smstest

/** Connection state shown on screen and in the notification. All access on the main thread. */
object AgentState {

    enum class Phase { STARTING, ENROLLING, REJECTED, CONNECTING, ONLINE, RETRYING }

    var phase = Phase.STARTING
        private set
    /** Shown while waiting for approval */
    var pairCode: String? = null
        private set
    /** Why the last attempt failed, or other detail for the current phase */
    var detail: String = ""
        private set

    private val listeners = mutableSetOf<() -> Unit>()

    fun addListener(l: () -> Unit) { listeners += l }
    fun removeListener(l: () -> Unit) { listeners -= l }

    fun set(phase: Phase, detail: String = "", pairCode: String? = null) {
        if (this.phase == phase && this.detail == detail && this.pairCode == pairCode) return
        this.phase = phase
        this.detail = detail
        this.pairCode = pairCode
        listeners.toList().forEach { it() }
    }

    fun summary(deviceName: String): String = when (phase) {
        Phase.STARTING -> "正在启动"
        Phase.ENROLLING -> if (pairCode != null) "等待后台批准，配对码 $pairCode" else "正在申请接入"
        Phase.REJECTED -> "接入申请被拒绝"
        Phase.CONNECTING -> "正在连接服务器"
        Phase.ONLINE -> "在线" + if (deviceName.isNotEmpty()) " · $deviceName" else ""
        Phase.RETRYING -> "连接中断，正在重连"
    }
}
